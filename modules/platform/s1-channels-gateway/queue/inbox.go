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
	q     sqlc.Querier
	lease time.Duration
}

func NewInbox(q sqlc.Querier, lease time.Duration) *Inbox {
	return &Inbox{q: q, lease: lease}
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

func (s *Inbox) Claim(ctx context.Context) (InboxJob, bool, error) {
	owner := uuid.New()
	row, err := s.q.ClaimInbox(ctx, sqlc.ClaimInboxParams{LockedBy: owner, LeaseSeconds: s.lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return InboxJob{}, false, nil
	}
	if err != nil {
		return InboxJob{}, false, fmt.Errorf("claim inbox: %w", err)
	}
	return InboxJob{ID: row.ID, Attempts: int(row.Attempts), Owner: owner, Row: row}, true, nil
}

func (s *Inbox) Heartbeat(ctx context.Context, job InboxJob) (bool, error) {
	n, err := s.q.ExtendInbox(ctx, sqlc.ExtendInboxParams{ID: job.ID, LockedBy: job.Owner, LeaseSeconds: s.lease.Seconds()})
	if err != nil {
		return false, fmt.Errorf("heartbeat inbox: %w", err)
	}
	return n > 0, nil
}

func (s *Inbox) Complete(ctx context.Context, job InboxJob) error {
	if err := s.q.CompleteInbox(ctx, sqlc.CompleteInboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("complete inbox: %w", err)
	}
	return nil
}

func (s *Inbox) Retry(ctx context.Context, job InboxJob, delay time.Duration) error {
	err := s.q.RetryInbox(ctx, sqlc.RetryInboxParams{ID: job.ID, LockedBy: job.Owner, DelaySeconds: delay.Seconds()})
	if err != nil {
		return fmt.Errorf("retry inbox: %w", err)
	}
	return nil
}

func (s *Inbox) Fail(ctx context.Context, job InboxJob) error {
	if err := s.q.FailInbox(ctx, sqlc.FailInboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("fail inbox: %w", err)
	}
	return nil
}

func (s *Inbox) Release(ctx context.Context, job InboxJob) error {
	if err := s.q.ReleaseInbox(ctx, sqlc.ReleaseInboxParams{ID: job.ID, LockedBy: job.Owner}); err != nil {
		return fmt.Errorf("release inbox: %w", err)
	}
	return nil
}
