package service

import "system1/platform/s1-channels-gateway/worker"

func decideInbox(attempts int, err error) worker.Result {
	switch {
	case err == nil:
		return worker.Done()
	case permanent(err):
		return worker.Failed()
	case inboxRetry.exhausted(attempts + 1):
		return worker.Failed()
	default:
		return worker.RetryIn(inboxRetry.delay(attempts))
	}
}
