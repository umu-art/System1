package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"system1/platform/s1-channels-gateway/store/sqlc"
)

const progressTimeout = 10 * time.Second

var errLeaseLost = errors.New("lease lost")

func (s *Outbox) MarkSent(ctx context.Context, job OutboxJob, externalID string) (OutboxJob, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), progressTimeout)
	defer cancel()
	n, err := s.q.SetOutboxSentExternalID(ctx, sqlc.SetOutboxSentExternalIDParams{ID: job.ID, LockedBy: job.Owner, SentExternalID: &externalID})
	if err := progressSaved(n, err); err != nil {
		return job, fmt.Errorf("mark outbox sent: %w", err)
	}
	job.Row.SentExternalID = &externalID
	return withoutAttempts(job), nil
}

func (s *Outbox) MarkSendFailed(ctx context.Context, job OutboxJob) (OutboxJob, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), progressTimeout)
	defer cancel()
	n, err := s.q.SetOutboxSendFailed(ctx, sqlc.SetOutboxSendFailedParams{ID: job.ID, LockedBy: job.Owner})
	if err := progressSaved(n, err); err != nil {
		return job, fmt.Errorf("mark outbox send failed: %w", err)
	}
	job.Row.SendFailed = true
	return withoutAttempts(job), nil
}

func progressSaved(n int64, err error) error {
	if err != nil {
		return err
	}
	if n == 0 {
		return errLeaseLost
	}
	return nil
}

func withoutAttempts(job OutboxJob) OutboxJob {
	job.Attempts = 0
	job.Row.Attempts = 0
	return job
}
