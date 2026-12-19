package service

import (
	"time"

	"system1/platform/s1-channels-gateway/worker"
)

const (
	inboxAttempts   = 11
	inboxFirstDelay = time.Second
	inboxMaxDelay   = time.Minute
)

func decideInbox(attempts int, err error) worker.Result {
	switch {
	case err == nil:
		return worker.Done()
	case permanent(err):
		return worker.Failed()
	case attempts+1 >= inboxAttempts:
		return worker.Failed()
	default:
		return worker.RetryIn(worker.Backoff(attempts, inboxFirstDelay, inboxMaxDelay))
	}
}
