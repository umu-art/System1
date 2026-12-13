package service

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

type OutboxStore struct {
	q sqlc.Querier
}

func NewOutboxStore(q sqlc.Querier) *OutboxStore {
	return &OutboxStore{q: q}
}

func (s *OutboxStore) Claim(ctx context.Context, owner uuid.UUID, lease time.Duration) (OutboxJob, bool, error) {
	row, err := s.q.ClaimOutbox(ctx, sqlc.ClaimOutboxParams{LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return OutboxJob{}, false, nil
	}
	if err != nil {
		return OutboxJob{}, false, fmt.Errorf("claim outbox: %w", err)
	}
	return OutboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *OutboxStore) Extend(ctx context.Context, id int64, owner uuid.UUID, lease time.Duration) (bool, error) {
	n, err := s.q.ExtendOutbox(ctx, sqlc.ExtendOutboxParams{ID: id, LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("extend outbox: %w", err)
	}
	return n > 0, nil
}

func (s *OutboxStore) Finish(ctx context.Context, id int64, owner uuid.UUID, o worker.Outcome, delay time.Duration) error {
	err := s.q.FinishOutbox(ctx, sqlc.FinishOutboxParams{
		ID:           id,
		LockedBy:     owner,
		Processed:    o == worker.Complete,
		Failed:       o == worker.Fail,
		Retried:      o == worker.Retry,
		DelaySeconds: delay.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("finish outbox: %w", err)
	}
	return nil
}
