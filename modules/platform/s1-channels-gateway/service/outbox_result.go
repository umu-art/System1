package service

import (
	"errors"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	sendAttempts   = 5
	sendFirstDelay = time.Second
	sendMaxDelay   = 8 * time.Second

	reportAttempts   = 11
	reportFirstDelay = time.Second
	reportMaxDelay   = time.Minute
)

func decideOutbox(job queue.OutboxJob, err error) worker.Result {
	attempts, firstDelay, maxDelay := sendAttempts, sendFirstDelay, sendMaxDelay
	if hasSendResult(job.Row) {
		attempts, firstDelay, maxDelay = reportAttempts, reportFirstDelay, reportMaxDelay
	}
	delay := worker.Backoff(job.Attempts, firstDelay, maxDelay)
	var me *messenger.Error
	switch {
	case err == nil:
		return worker.Done()
	case permanent(err), job.Attempts+1 >= attempts:
		return worker.Failed()
	case errors.As(err, &me):
		return worker.RetryIn(max(delay, me.RetryAfter))
	default:
		return worker.RetryIn(delay)
	}
}

// a retry would send the reply again, because the row has no send result
func decideUnsaved(err error) worker.Result {
	if err != nil {
		return worker.Failed()
	}
	return worker.Done()
}

func hasSendResult(row sqlc.ClaimOutboxRow) bool {
	return row.SentExternalID != nil || row.SendFailed
}

func resendable(attempts int, externalID string, err error) bool {
	return externalID == "" && !permanent(err) && !errors.Is(err, messenger.ErrMaybeSent) && attempts+1 < sendAttempts
}
