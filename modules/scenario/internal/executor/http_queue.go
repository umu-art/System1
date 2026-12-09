package executor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	httpRequestWorkers    = 4
	httpRequestWorkBudget = inlineHTTPBudget + 15*time.Second
	httpRequestLease      = httpRequestWorkBudget + 10*time.Second
)

type queuedHTTPRequest struct {
	EventText      string
	SegmentSteps   int
	Deadline       *time.Time
	LeaseUntil     time.Time
	AlreadyStarted bool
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
	_, err := tx.Exec(ctx, `INSERT INTO workflow.http_requests (run_id, event_text, segment_steps, deadline)
		VALUES ($1, $2, $3, $4)`, current.ID, request.EventText, request.SegmentSteps, request.Deadline)
	return err
}

// RunHTTPRequests runs queued HTTP steps independently of the poll_http worker.
func RunHTTPRequests(ctx context.Context, db *pgxpool.Pool) error {
	var workers sync.WaitGroup
	for range httpRequestWorkers {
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
		SELECT q.run_id, q.started FROM workflow.http_requests q
		JOIN workflow.runs r ON r.id = q.run_id
		JOIN owners.services s ON s.id = r.service_id
		WHERE q.ready_at <= now() AND r.status = 'waiting_http' AND NOT s.removed
		ORDER BY q.ready_at, q.run_id LIMIT 1 FOR UPDATE OF q SKIP LOCKED
	)
	UPDATE workflow.http_requests q
	SET ready_at = clock_timestamp() + $1::integer * interval '1 second', started = true
	FROM due, workflow.runs r WHERE q.run_id = due.run_id AND r.id = q.run_id
	RETURNING `+runColumns+`, q.event_text, q.segment_steps, q.deadline, q.ready_at, due.started`,
		int(httpRequestLease/time.Second)),
		&request.EventText, &request.SegmentSteps, &request.Deadline, &request.LeaseUntil, &request.AlreadyStarted)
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
	if request.Deadline == nil {
		deadline := time.Now().Add(inlineHTTPBudget)
		request.Deadline = &deadline
	}
	requestCtx, cancelRequest := context.WithDeadline(workCtx, *request.Deadline)
	next, stepErr := current.executeHTTP(requestCtx, current.BlockID, request.EventText, request.AlreadyStarted)
	cancelRequest()
	if err := workCtx.Err(); err != nil {
		return true, err
	}
	return true, finishQueuedHTTPRequest(workCtx, db, current, request, next, stepErr)
}

func finishQueuedHTTPRequest(ctx context.Context, db *pgxpool.Pool, prepared *run, request queuedHTTPRequest, next string, stepErr error) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		current, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+`
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			WHERE r.id = $1 AND r.current_block_id = $2 AND r.status = 'waiting_http' AND NOT s.removed
			FOR UPDATE OF r`, prepared.ID, prepared.BlockID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		// Dequeue the leased step in the same transaction that saves its result and schedules the next one.
		tag, err := tx.Exec(ctx, `DELETE FROM workflow.http_requests
			WHERE run_id = $1 AND ready_at = $2 AND ready_at > clock_timestamp()`, prepared.ID, request.LeaseUntil)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}

		sent := len(current.Data.Messages)
		if result, exists := prepared.Data.Results[prepared.BlockID]; exists {
			current.Data.Results[prepared.BlockID] = result
		}
		if stepErr != nil {
			current.fail(stepErr)
		} else {
			current.BlockID = next
			current.advanceSegment(ctx, request.EventText, request.SegmentSteps, request.Deadline)
		}
		return saveProgress(ctx, tx, current, sent, nil)
	})
}
