package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

type OutboxJob = worker.Job[sqlc.ClaimOutboxRow]

type OutboxItem struct {
	MessageID      uuid.UUID
	ChannelID      uuid.UUID
	ExternalChatID string
	Payload        []byte
}

type Outbox struct {
	q     sqlc.Querier
	lease time.Duration
}

func NewOutbox(q sqlc.Querier, lease time.Duration) *Outbox {
	return &Outbox{q: q, lease: lease}
}

func (s *Outbox) Insert(ctx context.Context, db sqlc.DBTX, item OutboxItem) (bool, error) {
	n, err := sqlc.New(db).CreateOutbox(ctx, sqlc.CreateOutboxParams{
		MessageID:      item.MessageID,
		ChannelID:      item.ChannelID,
		ExternalChatID: item.ExternalChatID,
		Payload:        item.Payload,
	})
	if err != nil {
		return false, fmt.Errorf("create outbox: %w", err)
	}
	return n > 0, nil
}

func (s *Outbox) Claim(ctx context.Context) (OutboxJob, bool, error) {
	owner := uuid.New()
	row, err := s.q.ClaimOutbox(ctx, sqlc.ClaimOutboxParams{LockedBy: owner, LeaseSeconds: s.lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return OutboxJob{}, false, nil
	}
	if err != nil {
		return OutboxJob{}, false, fmt.Errorf("claim outbox: %w", err)
	}
	return OutboxJob{ID: row.ID, Attempts: int(row.Attempts), Owner: owner, Row: row}, true, nil
}

func (s *Outbox) Heartbeat(ctx context.Context, job OutboxJob) (bool, error) {
	n, err := s.q.ExtendOutbox(ctx, sqlc.ExtendOutboxParams{ID: job.ID, LockedBy: job.Owner, LeaseSeconds: s.lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("heartbeat outbox: %w", err)
	}
	return n > 0, nil
}

func (s *Outbox) Complete(ctx context.Context, job OutboxJob) error {
	if err := s.q.CompleteOutbox(ctx, sqlc.CompleteOutboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("complete outbox: %w", err)
	}
	return nil
}

func (s *Outbox) Retry(ctx context.Context, job OutboxJob, delay time.Duration) error {
	err := s.q.RetryOutbox(ctx, sqlc.RetryOutboxParams{ID: job.ID, LockedBy: job.Owner, DelaySeconds: delay.Seconds()})
	if err != nil {
		return fmt.Errorf("retry outbox: %w", err)
	}
	return nil
}

func (s *Outbox) Fail(ctx context.Context, job OutboxJob) error {
	if err := s.q.FailOutbox(ctx, sqlc.FailOutboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("fail outbox: %w", err)
	}
	return nil
}

func (s *Outbox) Release(ctx context.Context, job OutboxJob) error {
	if err := s.q.ReleaseOutbox(ctx, sqlc.ReleaseOutboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("release outbox: %w", err)
	}
	return nil
}
