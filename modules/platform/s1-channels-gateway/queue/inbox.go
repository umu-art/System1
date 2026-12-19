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

type InboxJob = worker.Job[sqlc.ClaimInboxRow]

type InboxItem struct {
	ChannelID      uuid.UUID
	ExternalChatID string
	DedupKey       string
	Payload        []byte
}

type Inbox struct {
	q sqlc.Querier
}

func NewInbox(q sqlc.Querier) *Inbox {
	return &Inbox{q: q}
}

func (s *Inbox) Insert(ctx context.Context, db sqlc.DBTX, item InboxItem) (bool, error) {
	n, err := sqlc.New(db).CreateInbox(ctx, sqlc.CreateInboxParams{
		ChannelID:      item.ChannelID,
		ExternalChatID: item.ExternalChatID,
		DedupKey:       item.DedupKey,
		Payload:        item.Payload,
	})
	if err != nil {
		return false, fmt.Errorf("create inbox: %w", err)
	}
	return n > 0, nil
}

func (s *Inbox) Claim(ctx context.Context, owner uuid.UUID, lease time.Duration) (InboxJob, bool, error) {
	row, err := s.q.ClaimInbox(ctx, sqlc.ClaimInboxParams{LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxJob{}, false, nil
	}
	if err != nil {
		return InboxJob{}, false, fmt.Errorf("claim inbox: %w", err)
	}
	return InboxJob{ID: row.ID, Attempts: int(row.Attempts), Row: row}, true, nil
}

func (s *Inbox) Extend(ctx context.Context, id int64, owner uuid.UUID, lease time.Duration) (bool, error) {
	n, err := s.q.ExtendInbox(ctx, sqlc.ExtendInboxParams{ID: id, LockedBy: owner, LeaseSeconds: lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("extend inbox: %w", err)
	}
	return n > 0, nil
}

func (s *Inbox) Finish(ctx context.Context, id int64, owner uuid.UUID, o worker.Outcome, delay time.Duration) error {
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
