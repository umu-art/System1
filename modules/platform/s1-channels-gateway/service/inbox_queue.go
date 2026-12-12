package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	firstDelay = 5 * time.Second
	maxDelay   = 5 * time.Minute
	retryFor   = time.Hour
)

type InboxJob = worker.Job[sqlc.ClaimInboxRow]

type InboxQueue struct {
	q sqlc.Querier
}

func NewInboxQueue(q sqlc.Querier) *InboxQueue {
	return &InboxQueue{q: q}
}

func (s *InboxQueue) Claim(ctx context.Context, lease time.Duration) (InboxJob, bool, error) {
	row, err := s.q.ClaimInbox(ctx, lease.Seconds())
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxJob{}, false, nil
	}
	if err != nil {
		return InboxJob{}, false, fmt.Errorf("claim inbox: %w", err)
	}
	return InboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *InboxQueue) NextTryAt(ctx context.Context) (time.Time, bool, error) {
	at, err := s.q.NextInboxTryAt(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next inbox try at: %w", err)
	}
	return at, true, nil
}

func (s *InboxQueue) Complete(ctx context.Context, id int64) error {
	if err := s.q.CompleteInbox(ctx, id); err != nil {
		return fmt.Errorf("complete inbox: %w", err)
	}
	return nil
}

func (s *InboxQueue) Retry(ctx context.Context, id int64, delay time.Duration) error {
	if err := s.q.RetryInbox(ctx, sqlc.RetryInboxParams{ID: id, DelaySeconds: delay.Seconds()}); err != nil {
		return fmt.Errorf("retry inbox: %w", err)
	}
	return nil
}

func (s *InboxQueue) Fail(ctx context.Context, id int64) error {
	if err := s.q.FailInbox(ctx, id); err != nil {
		return fmt.Errorf("fail inbox: %w", err)
	}
	return nil
}

func (s *InboxQueue) Release(ctx context.Context, id int64) error {
	if err := s.q.ReleaseInbox(ctx, id); err != nil {
		return fmt.Errorf("release inbox: %w", err)
	}
	return nil
}

func (s *InboxQueue) Delay(job InboxJob, _ error) (time.Duration, bool) {
	return defaultDelay(job.Attempts)
}

func defaultDelay(attempts int) (time.Duration, bool) {
	next, waited := worker.Backoff(attempts, firstDelay, maxDelay)
	return next, waited < retryFor
}
