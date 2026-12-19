package service

import (
	"errors"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

func decideOutbox(job queue.OutboxJob, err error) worker.Result {
	policy := sendRetry
	if hasSendResult(job.Row) {
		policy = reportRetry
	}
	delay := policy.delay(job.Attempts)
	var me *messenger.Error
	switch {
	case err == nil:
		return worker.Done()
	case permanent(err), policy.exhausted(job.Attempts + 1):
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
	return externalID == "" && !permanent(err) && !errors.Is(err, messenger.ErrMaybeSent) && !sendRetry.exhausted(attempts+1)
}
