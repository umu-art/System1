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
	if p.Request.Method != http.MethodGet || p.Request.Body != nil || p.Request.Retry.MaxAttempts > 1 {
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

func (r *run) resumeHTTPPoll(ctx context.Context) error {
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
		fresh, check := r.requestHTTP(pollCtx, p.Request, poll.EventText)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result = fresh
		poll.Checks++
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

// RunHTTPPoller resumes due HTTP blocks and polls even when no new dialog messages arrive.
func RunHTTPPoller(ctx context.Context, db *pgxpool.Pool) error {
	for ctx.Err() == nil {
		found, err := pollOneHTTPRun(ctx, db)
		if err != nil && ctx.Err() == nil {
			slog.Error("could not resume workflow HTTP", "error", err)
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
	current, err := processHTTPRun(ctx, db, "")
	return current != nil, err
}

// API callers can keep advancing their own run after the commit. The worker can
// also claim the saved step if the initiating process stops or returns early.
func runPendingHTTP(ctx context.Context, db *pgxpool.Pool, current *run) (*run, error) {
	if current.HTTPRequest == nil || ctx.Err() != nil {
		return current, nil
	}
	// The committed event belongs to the workflow even if the API client disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), httpPollWorkBudget)
	defer cancel()
	for current.HTTPRequest != nil {
		next, err := processHTTPRun(ctx, db, current.ID)
		if err != nil || next == nil {
			return current, err
		}
		current = next
	}
	return current, nil
}

func claimHTTPRun(ctx context.Context, db *pgxpool.Pool, runID string) (*run, bool, error) {
	var alreadyStarted bool
	// This statement commits the lease before the caller can perform an external request.
	current, err := scanRun(db.QueryRow(ctx, `WITH due AS (
		SELECT r.id, COALESCE((r.http_request ->> 'started')::boolean, false) AS started
		FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
		WHERE r.status = 'waiting_http' AND NOT s.removed
		  AND (r.next_http_poll_at <= now() OR r.next_http_request_at <= now())
		  AND ($2::text = '' OR (r.id = NULLIF($2, '')::uuid AND r.next_http_request_at <= now()))
		ORDER BY LEAST(r.next_http_poll_at, r.next_http_request_at), r.id
		LIMIT 1 FOR UPDATE OF r SKIP LOCKED
	)
	UPDATE workflow.runs r
	SET next_http_poll_at = CASE WHEN r.next_http_poll_at IS NOT NULL
			THEN clock_timestamp() + $1::integer * interval '1 second' END,
		next_http_request_at = CASE WHEN r.next_http_request_at IS NOT NULL
			THEN clock_timestamp() + $1::integer * interval '1 second' END,
		http_request = CASE WHEN r.http_request IS NOT NULL
			THEN jsonb_set(r.http_request, '{started}', 'true'::jsonb) END
	FROM due WHERE r.id = due.id RETURNING `+runColumns+`, due.started`,
		int(httpPollLease/time.Second), runID), &alreadyStarted)
	return current, alreadyStarted, err
}

func processHTTPRun(ctx context.Context, db *pgxpool.Pool, runID string) (*run, error) {
	current, alreadyStarted, err := claimHTTPRun(ctx, db, runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	workCtx, cancel := context.WithTimeout(ctx, httpPollWorkBudget)
	defer cancel()
	sent := len(current.Data.Messages)
	var continuation func()
	var leaseUntil time.Time
	if request := current.HTTPRequest; request != nil {
		leaseUntil = *current.NextHTTPRequestAt
		deadline := request.Deadline
		if deadline.IsZero() {
			deadline = time.Now().Add(inlineHTTPBudget)
		}
		requestCtx, cancelRequest := context.WithDeadline(workCtx, deadline)
		next, err := current.executeHTTP(requestCtx, current.BlockID, request.EventText, alreadyStarted)
		cancelRequest()
		continuation = func() {
			current.NextHTTPRequestAt, current.HTTPRequest = nil, nil
			if err != nil {
				current.fail(err)
				return
			}
			current.BlockID = next
			current.advanceSegment(workCtx, request.EventText, request.Steps, deadline)
		}
	} else {
		leaseUntil = *current.NextHTTPPollAt
		if err := current.loadDialogVariables(workCtx, db); err != nil {
			return current, err
		}
		if err := current.resumeHTTPPoll(withCredentialDB(workCtx, db)); err != nil {
			return current, err
		}
	}
	if err := workCtx.Err(); err != nil {
		return current, err
	}
	return current, storeHTTPProgress(workCtx, db, current, sent, leaseUntil, continuation)
}

func storeHTTPProgress(ctx context.Context, db *pgxpool.Pool, current *run, sent int, leaseUntil time.Time, continuation func()) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var live runState
		err := tx.QueryRow(ctx, `SELECT jsonb_build_object('messages', r.state -> 'messages', 'events', r.state -> 'events')
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			WHERE r.id = $1 AND r.status = 'waiting_http' AND COALESCE(r.next_http_poll_at, r.next_http_request_at) = $2
			  AND $2 > clock_timestamp() AND NOT s.removed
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
		if continuation != nil {
			continuation()
		}
		return saveProgress(ctx, tx, current, len(live.Messages), nil)
	})
}
