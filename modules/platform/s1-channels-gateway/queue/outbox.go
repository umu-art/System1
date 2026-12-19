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
	q sqlc.Querier
}

func NewOutbox(q sqlc.Querier) *Outbox {
	return &Outbox{q: q}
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

func (s *Outbox) Claim(ctx context.Context, owner uuid.UUID, lease time.Duration) (OutboxJob, bool, error) {
	row, err := s.q.ClaimOutbox(ctx, sqlc.ClaimOutboxParams{LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return OutboxJob{}, false, nil
	}
	if err != nil {
		return OutboxJob{}, false, fmt.Errorf("claim outbox: %w", err)
	}
	return OutboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *Outbox) Extend(ctx context.Context, id int64, owner uuid.UUID, lease time.Duration) (bool, error) {
	n, err := s.q.ExtendOutbox(ctx, sqlc.ExtendOutboxParams{ID: id, LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("extend outbox: %w", err)
	}
	return n > 0, nil
}

func (s *Outbox) Finish(ctx context.Context, id int64, owner uuid.UUID, o worker.Outcome, delay time.Duration) error {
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
