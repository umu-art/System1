package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	sendFirstDelay    = time.Second
	sendAttempts      = 5
	firstSendDeadline = 30 * time.Second
)

type OutboxJob = worker.Job[sqlc.ClaimOutboxRow]

type OutboxQueue struct {
	q sqlc.Querier
}

func NewOutboxQueue(q sqlc.Querier) *OutboxQueue {
	return &OutboxQueue{q: q}
}

func (s *OutboxQueue) Claim(ctx context.Context, lease time.Duration) (OutboxJob, bool, error) {
	row, err := s.q.ClaimOutbox(ctx, lease.Seconds())
	if errors.Is(err, pgx.ErrNoRows) {
		return OutboxJob{}, false, nil
	}
	if err != nil {
		return OutboxJob{}, false, fmt.Errorf("claim outbox: %w", err)
	}
	return OutboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *OutboxQueue) NextTryAt(ctx context.Context) (time.Time, bool, error) {
	at, err := s.q.NextOutboxTryAt(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next outbox try at: %w", err)
	}
	return at, true, nil
}

func (s *OutboxQueue) Complete(ctx context.Context, id int64) error {
	if err := s.q.CompleteOutbox(ctx, id); err != nil {
		return fmt.Errorf("complete outbox: %w", err)
	}
	return nil
}

func (s *OutboxQueue) Retry(ctx context.Context, id int64, delay time.Duration) error {
	if err := s.q.RetryOutbox(ctx, sqlc.RetryOutboxParams{ID: id, DelaySeconds: delay.Seconds()}); err != nil {
		return fmt.Errorf("retry outbox: %w", err)
	}
	return nil
}

func (s *OutboxQueue) Fail(ctx context.Context, id int64) error {
	if err := s.q.FailOutbox(ctx, id); err != nil {
		return fmt.Errorf("fail outbox: %w", err)
	}
	return nil
}

func (s *OutboxQueue) Release(ctx context.Context, id int64) error {
	if err := s.q.ReleaseOutbox(ctx, id); err != nil {
		return fmt.Errorf("release outbox: %w", err)
	}
	return nil
}

func (s *OutboxQueue) Delay(job OutboxJob, err error) (time.Duration, bool) {
	var r *sendRetry
	if errors.As(err, &r) {
		return r.delay, true
	}
	return defaultDelay(job.Attempts)
}

type sendRetry struct {
	err   error
	delay time.Duration
}

func (e *sendRetry) Error() string { return e.err.Error() }

func (e *sendRetry) Unwrap() error { return e.err }

func sendDelay(row sqlc.ClaimOutboxRow, err error) (time.Duration, bool) {
	if worker.Permanent(err) || errors.Is(err, messenger.ErrMaybeSent) || row.Attempts+1 >= sendAttempts {
		return 0, false
	}
	delay := sendFirstDelay << row.Attempts
	var me *messenger.Error
	if errors.As(err, &me) {
		delay = max(delay, me.RetryAfter)
	}
	return delay, true
}
