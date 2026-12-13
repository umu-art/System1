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

type InboxJob = worker.Job[sqlc.ClaimInboxRow]

type InboxStore struct {
	q sqlc.Querier
}

func NewInboxStore(q sqlc.Querier) *InboxStore {
	return &InboxStore{q: q}
}

func (s *InboxStore) Claim(ctx context.Context, owner uuid.UUID, lease time.Duration) (InboxJob, bool, error) {
	row, err := s.q.ClaimInbox(ctx, sqlc.ClaimInboxParams{LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxJob{}, false, nil
	}
	if err != nil {
		return InboxJob{}, false, fmt.Errorf("claim inbox: %w", err)
	}
	return InboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *InboxStore) Extend(ctx context.Context, id int64, owner uuid.UUID, lease time.Duration) (bool, error) {
	n, err := s.q.ExtendInbox(ctx, sqlc.ExtendInboxParams{ID: id, LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("extend inbox: %w", err)
	}
	return n > 0, nil
}

func (s *InboxStore) Finish(ctx context.Context, id int64, owner uuid.UUID, o worker.Outcome, delay time.Duration) error {
	err := s.q.FinishInbox(ctx, sqlc.FinishInboxParams{
		ID:           id,
		LockedBy:     owner,
		Processed:    o == worker.Complete,
		Failed:       o == worker.Fail,
		Retried:      o == worker.Retry,
		DelaySeconds: delay.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("finish inbox: %w", err)
	}
	return nil
}
