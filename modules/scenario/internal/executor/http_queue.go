package executor

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"system1/scenario/internal/workflowhttp"
)

const (
	httpRequestWorkBudget = inlineHTTPBudget + 15*time.Second
	httpRequestLease      = httpRequestWorkBudget + 10*time.Second
)

type queuedHTTPRequest struct {
	SequenceNumber int
	EventText      string
	SegmentSteps   int
	Deadline       *time.Time
	LeaseUntil     time.Time
	AlreadyStarted bool
	Files          bool
}

func (r *run) scheduleHTTPRequest(eventText string, steps int, deadline *time.Time) {
	r.PendingHTTP = &queuedHTTPRequest{EventText: eventText, SegmentSteps: steps, Deadline: deadline}
	r.Status = waitingHTTP
}

func enqueueRunWork(ctx context.Context, tx pgx.Tx, current *run, sent int) error {
	if err := enqueueReplies(ctx, tx, current, sent); err != nil {
		return err
	}
	request := current.PendingHTTP
	if request == nil {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO workflow.http_requests AS q
		(run_id, sequence_number, block_id, event_text, segment_steps, deadline, outcome)
		VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $7 THEN 'files_pending' END)
		ON CONFLICT (run_id, sequence_number) DO UPDATE
		SET event_text = excluded.event_text, segment_steps = excluded.segment_steps,
		    deadline = excluded.deadline, outcome = excluded.outcome
		WHERE q.block_id = excluded.block_id AND q.started_at IS NULL AND q.completed_at IS NULL`,
		current.ID, current.Data.Steps, current.BlockID, request.EventText, request.SegmentSteps, request.Deadline, request.Files)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("cannot queue HTTP request with an existing incompatible step")
	}
	return nil
}

// RunHTTPRequests runs queued HTTP steps independently of the poll_http worker.
func RunHTTPRequests(ctx context.Context, db *pgxpool.Pool) error {
	count, err := strconv.Atoi(workflowhttp.Env("WORKFLOW_HTTP_REQUEST_WORKERS", "4"))
	if err != nil || count < 1 {
		return errors.New("WORKFLOW_HTTP_REQUEST_WORKERS must be a positive integer")
	}
	var workers sync.WaitGroup
	for range count {
		workers.Go(func() {
			for ctx.Err() == nil {
				found, err := workOneHTTPRequest(ctx, db)
				if err != nil && ctx.Err() == nil {
					slog.Error("could not resume workflow HTTP request", "error", err)
				}
				if !found || err != nil {
					pause(ctx, 250*time.Millisecond)
				}
			}
		})
	}
	workers.Wait()
	return nil
}

func claimHTTPRequest(ctx context.Context, db *pgxpool.Pool) (*run, queuedHTTPRequest, error) {
	var request queuedHTTPRequest
	// Only the queue row is locked, and the lease commits before any external call.
	current, err := scanRun(db.QueryRow(ctx, `WITH due AS (
		SELECT q.run_id, q.sequence_number, q.started_at IS NOT NULL AND q.outcome IS DISTINCT FROM 'files_pending' AS already_started
		FROM workflow.http_requests q
		WHERE q.completed_at IS NULL AND q.ready_at <= now()
		  AND q.sequence_number = (
			SELECT pending.sequence_number FROM workflow.http_requests pending
			WHERE pending.run_id = q.run_id AND pending.completed_at IS NULL
			ORDER BY pending.sequence_number LIMIT 1
		  )
		  AND (
			SELECT r.status = 'waiting_http' AND NOT s.removed AND r.current_block_id = q.block_id
			    AND (r.state->>'steps')::integer = q.sequence_number
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			WHERE r.id = q.run_id
		  )
		ORDER BY q.ready_at, q.run_id, q.sequence_number LIMIT 1 FOR UPDATE OF q SKIP LOCKED
	)
	UPDATE workflow.http_requests q
	SET ready_at = clock_timestamp() + $1::integer * interval '1 second',
	    started_at = COALESCE(q.started_at, clock_timestamp()),
	    outcome = CASE WHEN q.outcome = 'files_pending' THEN 'downloading' ELSE q.outcome END
	FROM due, workflow.runs r
	WHERE q.run_id = due.run_id AND q.sequence_number = due.sequence_number AND r.id = q.run_id
	RETURNING `+runColumns+`, q.sequence_number, q.event_text, q.segment_steps, q.deadline, q.ready_at, due.already_started, COALESCE(q.outcome = 'downloading', false)`,
		int(httpRequestLease/time.Second)),
		&request.SequenceNumber, &request.EventText, &request.SegmentSteps, &request.Deadline, &request.LeaseUntil, &request.AlreadyStarted, &request.Files)
	return current, request, err
}

func workOneHTTPRequest(ctx context.Context, db *pgxpool.Pool) (bool, error) {
	current, request, err := claimHTTPRequest(ctx, db)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	workCtx, cancel := context.WithTimeout(ctx, httpRequestWorkBudget)
	defer cancel()
	if err := current.loadDialogVariables(workCtx, db); err != nil {
		return true, err
	}
	if request.Deadline == nil {
		deadline := time.Now().Add(inlineHTTPBudget)
		request.Deadline = &deadline
	}
	requestCtx, cancelRequest := context.WithDeadline(workCtx, *request.Deadline)
	requestCtx = withCredentialDB(requestCtx, db)
	var next, outcome string
	var stepErr error
	if request.Files {
		next, outcome, stepErr = current.executeHTTPFiles(requestCtx, current.BlockID, request.EventText, request.AlreadyStarted)
	} else {
		next, outcome, stepErr = current.executeHTTP(requestCtx, current.BlockID, request.EventText, request.AlreadyStarted, serviceHTTPBudget(db, current.ServiceID))
	}
	cancelRequest()
	if err := workCtx.Err(); err != nil {
		return true, err
	}
	return true, finishQueuedHTTPRequest(workCtx, db, current, request, next, outcome, stepErr)
}

func finishQueuedHTTPRequest(ctx context.Context, db *pgxpool.Pool, prepared *run, request queuedHTTPRequest, next, outcome string, stepErr error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		current, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+`
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			WHERE r.id = $1 AND r.current_block_id = $2 AND (r.state->>'steps')::integer = $3
			  AND r.status = 'waiting_http' AND NOT s.removed
			FOR UPDATE OF r`, prepared.ID, prepared.BlockID, request.SequenceNumber))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		result := prepared.Data.Results[prepared.BlockID].(map[string]any)
		if outcome == filesPending {
			// Сохраняем ответ и переводим ту же запись очереди на скачивание без повтора запроса генерации.
			tag, err := tx.Exec(ctx, `UPDATE workflow.http_requests
				SET outcome = 'files_pending', ready_at = clock_timestamp(), deadline = $4
				WHERE run_id = $1 AND sequence_number = $2 AND ready_at = $3
				  AND ready_at > clock_timestamp() AND completed_at IS NULL`,
				prepared.ID, request.SequenceNumber, request.LeaseUntil, request.Deadline)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			current.Data.Results[prepared.BlockID] = result
			return saveProgress(ctx, tx, current, len(current.Data.Messages), nil)
		}
		var status *int
		if value, ok := result["status"].(float64); ok {
			code := int(value)
			status = &code
		}
		attempts, _ := result["attempts"].(int)
		if n, ok := result["attempts"].(float64); ok {
			attempts = int(n)
		}
		message, _ := result["error"].(string)
		tag, err := tx.Exec(ctx, `UPDATE workflow.http_requests
			SET completed_at = clock_timestamp(), outcome = $4, http_status = $5, attempts = $6,
			    error_message = NULLIF($7, ''), event_text = NULL
			WHERE run_id = $1 AND sequence_number = $2 AND ready_at = $3
			  AND ready_at > clock_timestamp() AND completed_at IS NULL`,
			prepared.ID, request.SequenceNumber, request.LeaseUntil, outcome, status, attempts, message)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}

		if err := current.loadDialogVariables(ctx, tx); err != nil {
			return err
		}
		sent := len(current.Data.Messages)
		current.Data.Results[prepared.BlockID] = result
		if stepErr != nil {
			current.fail(stepErr)
		} else {
			current.BlockID = next
			current.advanceSegment(withCredentialDB(ctx, tx), request.EventText, request.SegmentSteps, request.Deadline)
		}
		return saveProgress(ctx, tx, current, sent, nil)
	})
}
