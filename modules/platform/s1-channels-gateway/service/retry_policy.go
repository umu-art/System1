package service

import (
	"time"

	"system1/platform/s1-channels-gateway/worker"
)

type retryPolicy struct {
	attempts int
	first    time.Duration
	max      time.Duration
}

var (
	inboxRetry  = retryPolicy{attempts: 11, first: time.Second, max: time.Minute}
	sendRetry   = retryPolicy{attempts: 5, first: time.Second, max: 8 * time.Second}
	reportRetry = retryPolicy{attempts: 11, first: time.Second, max: time.Minute}
)

func (p retryPolicy) exhausted(attemptsMade int) bool {
	return attemptsMade >= p.attempts
}

func (p retryPolicy) delay(attemptsMade int) time.Duration {
	return worker.Backoff(attemptsMade, p.first, p.max)
}
