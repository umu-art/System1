package service

import (
	"errors"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	outboxAttempts   = 5
	outboxFirstDelay = time.Second
	outboxMaxDelay   = 8 * time.Second
)

var errResultNotSaved = errors.New("delivery result not saved")

func decideOutbox(attempts int, err error) worker.Result {
	var me *messenger.Error
	switch {
	case err == nil:
		return worker.Done()
	case errors.Is(err, errResultNotSaved), permanent(err):
		return worker.Failed()
	case !attemptsLeft(attempts):
		return worker.Failed()
	case errors.As(err, &me):
		return worker.RetryIn(max(worker.Backoff(attempts, outboxFirstDelay, outboxMaxDelay), me.RetryAfter))
	default:
		return worker.RetryIn(worker.Backoff(attempts, outboxFirstDelay, outboxMaxDelay))
	}
}

func resendable(attempts int, externalID string, err error) bool {
	return externalID == "" && !permanent(err) && !errors.Is(err, messenger.ErrMaybeSent) && attemptsLeft(attempts)
}

func attemptsLeft(attempts int) bool {
	return attempts+1 < outboxAttempts
}
