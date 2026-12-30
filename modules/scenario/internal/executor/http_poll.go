package executor

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type httpPollState struct {
	Deadline  time.Time `json:"deadline"`
	EventText string    `json:"eventText,omitempty"`
	Checks    int       `json:"checks"`
}

type httpPollParameters struct {
	Request     httpParameters
	IntervalMS  int    `json:"interval_ms"`
	DeadlineMS  int    `json:"deadline_ms"`
	SuccessWhen string `json:"success_when"`
	FailureWhen string `json:"failure_when"`
	On          map[string]string
}

func (p httpPollParameters) interval() time.Duration {
	if p.IntervalMS <= 0 {
		return 2 * time.Second
	}
	return time.Duration(p.IntervalMS) * time.Millisecond
}

func (p httpPollParameters) deadline() time.Duration {
	if p.DeadlineMS <= 0 {
		return 2 * time.Minute
	}
	return time.Duration(p.DeadlineMS) * time.Millisecond
}

func (r *run) pollParameters(id string) (httpPollParameters, error) {
	var p httpPollParameters
	if err := json.Unmarshal(r.Graph[id].Metadata, &p); err != nil || p.SuccessWhen == "" {
		return p, errors.New("Invalid HTTP poll metadata")
	}
	if p.Request.Method == "" {
		p.Request.Method = http.MethodGet
	}
	if p.Request.Response.Type == "file" || p.Request.Method != http.MethodGet || p.Request.Body != nil || p.Request.Retry.MaxAttempts > 1 {
		return p, errors.New("HTTP polling requires a GET status request")
	}
	return p, nil
}

func (r *run) beginHTTPPoll(id, eventText string) error {
	p, err := r.pollParameters(id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	r.NextHTTPPollAt = &now
	r.Data.HTTPPoll = &httpPollState{Deadline: now.Add(p.deadline()), EventText: eventText}
	delete(r.Data.Results, id)
	r.Status = waitingHTTP
	return nil
}

func (r *run) resumeHTTPPoll(ctx context.Context, reserve reserveHTTPAttempt) error {
	id := r.BlockID
	p, err := r.pollParameters(id)
	poll := r.Data.HTTPPoll
	if err != nil || poll == nil {
		r.fail(errors.New("Invalid saved HTTP poll"))
		return nil
	}

	result, _ := r.Data.Results[id].(map[string]any)
	if result == nil {
		result = emptyHTTPResult()
	}
	outcome := httpOutcome{port: "timeout", err: errors.New("HTTP polling deadline exceeded")}
	if time.Now().Before(poll.Deadline) {
		pollCtx, cancel := context.WithDeadline(ctx, poll.Deadline)
		fresh, check := r.requestHTTP(pollCtx, p.Request, poll.EventText, reserve)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result = fresh
		if attempts, _ := fresh["attempts"].(int); attempts > 0 {
			poll.Checks++
		}
		if time.Now().Before(poll.Deadline) {
			outcome = r.pollOutcome(p, poll.EventText, result, check)
		}
	}
	result["checks"] = poll.Checks

	if outcome.port == "" {
		if outcome.err != nil {
			result["error"] = outcome.err.Error()
		}
		r.Data.Results[id] = result
		next := time.Now().UTC().Add(max(p.interval(), outcome.retryAfter))
		if poll.Deadline.Before(next) {
			next = poll.Deadline
		}
		r.NextHTTPPollAt = &next
		return nil
	}

	r.NextHTTPPollAt, r.Data.HTTPPoll = nil, nil
	delete(result, "error")
	if outcome.port == "success" && len(p.Request.Response.Files) > 0 {
		r.Data.Results[id] = result
		r.scheduleHTTPRequest(poll.EventText, 0, nil)
		r.PendingHTTP.Files = true
		return nil
	}
	next, err := r.finishHTTP(id, p.On, result, outcome.port, outcome.err)
	if err != nil {
		r.fail(err)
		return nil
	}
	r.BlockID = next
	r.advance(ctx, poll.EventText)
	return nil
}

func (r *run) pollOutcome(p httpPollParameters, text string, result map[string]any, check httpOutcome) httpOutcome {
	if check.retryable {
		check.port = ""
		return check
	}
	if check.err != nil {
		return check
	}
	vars := map[string]any{"response": result}
	if p.FailureWhen != "" {
		failed, err := r.predicate(p.FailureWhen, text, vars)
		if err != nil {
			return httpOutcome{port: "error", err: errors.New("Could not evaluate HTTP polling failure condition")}
		}
		if failed {
			return httpOutcome{port: "error", err: errors.New("External HTTP job failed")}
		}
	}
	done, err := r.predicate(p.SuccessWhen, text, vars)
	if err != nil {
		return httpOutcome{port: "error", err: errors.New("Could not evaluate HTTP polling success condition")}
	}
	if done {
		return httpOutcome{port: "success"}
	}
	return httpOutcome{}
}

// RunHTTPPoller resumes due runs even when no new dialog messages arrive.
func RunHTTPPoller(ctx context.Context, db *pgxpool.Pool) error {
	for ctx.Err() == nil {
		found, err := pollOneHTTPRun(ctx, db)
		if err != nil && ctx.Err() == nil {
			slog.Error("could not resume HTTP poll", "error", err)
		}
		if !found || err != nil {
			_ = waitHTTPRetry(ctx, 250*time.Millisecond)
		}
	}
	return nil
}

const (
	httpPollWorkBudget = inlineHTTPBudget + defaultHTTPTimeoutMS*time.Millisecond + 5*time.Second
	httpPollLease      = httpPollWorkBudget + 10*time.Second
)

func pollOneHTTPRun(ctx context.Context, db *pgxpool.Pool) (bool, error) {
	// One statement takes the row lock, reserves the work and releases the lock.
	current, err := scanRun(db.QueryRow(ctx, `WITH due AS (
		SELECT r.id FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
		WHERE r.status = 'waiting_http' AND r.next_http_poll_at <= now() AND NOT s.removed
		ORDER BY r.next_http_poll_at, r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED
	)
	UPDATE workflow.runs r
	SET next_http_poll_at = clock_timestamp() + $1::integer * interval '1 second'
	FROM due WHERE r.id = due.id RETURNING `+runColumns, int(httpPollLease/time.Second)))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	leaseUntil := *current.NextHTTPPollAt
	sent := len(current.Data.Messages)
	workCtx, cancel := context.WithTimeout(ctx, httpPollWorkBudget)
	defer cancel()
	if err := current.loadDialogVariables(workCtx, db); err != nil {
		return true, err
	}
	if err := current.resumeHTTPPoll(withCredentialDB(workCtx, db), serviceHTTPBudget(db, current.ServiceID)); err != nil {
		return true, err
	}
	if err := workCtx.Err(); err != nil {
		return true, err
	}
	return true, storeHTTPPollProgress(ctx, db, current, sent, leaseUntil)
}

func storeHTTPPollProgress(ctx context.Context, db *pgxpool.Pool, current *run, sent int, leaseUntil time.Time) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var live runState
		err := tx.QueryRow(ctx, `SELECT jsonb_build_object('messages', r.state -> 'messages', 'events', r.state -> 'events')
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			WHERE r.id = $1 AND r.status = 'waiting_http' AND r.next_http_poll_at = $2
			  AND r.next_http_poll_at > clock_timestamp() AND NOT s.removed
			FOR UPDATE OF r`, current.ID, leaseUntil).Scan(&live)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		// Messages can be delivered and command reminders appended while HTTP is in flight.
		current.Data.Messages = append(live.Messages, current.Data.Messages[sent:]...)
		current.Data.Events = live.Events
		return saveProgress(ctx, tx, current, len(live.Messages), nil)
	})
}
