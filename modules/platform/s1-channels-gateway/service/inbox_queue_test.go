package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/service"
)

func TestInboxDelay(t *testing.T) {
	q := service.NewInboxQueue(nil)
	for _, tc := range []struct {
		attempts int
		delay    time.Duration
		retry    bool
	}{
		{attempts: 0, delay: 5 * time.Second, retry: true},
		{attempts: 1, delay: 10 * time.Second, retry: true},
		{attempts: 5, delay: 160 * time.Second, retry: true},
		{attempts: 6, delay: 5 * time.Minute, retry: true},
		{attempts: 16, delay: 5 * time.Minute, retry: true},
		{attempts: 17, delay: 5 * time.Minute, retry: false},
	} {
		delay, retry := q.Delay(service.InboxJob{Attempts: tc.attempts}, nil)
		require.Equal(t, tc.delay, delay, tc.attempts)
		require.Equal(t, tc.retry, retry, tc.attempts)
	}
}
