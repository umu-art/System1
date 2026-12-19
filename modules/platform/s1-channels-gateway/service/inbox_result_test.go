package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/worker"
)

var errTransient = errors.New("connection reset")

func TestDecideInbox(t *testing.T) {
	for name, tc := range map[string]struct {
		attempts int
		err      error
		want     worker.Result
	}{
		"success":            {err: nil, want: worker.Done()},
		"transient":          {attempts: 2, err: errTransient, want: worker.RetryIn(4 * time.Second)},
		"timeout":            {err: fmt.Errorf("call: %w", context.DeadlineExceeded), want: worker.RetryIn(time.Second)},
		"platform 429":       {err: &messenger.Error{Status: http.StatusTooManyRequests}, want: worker.RetryIn(time.Second)},
		"delay capped":       {attempts: 9, err: errTransient, want: worker.RetryIn(time.Minute)},
		"attempts used up":   {attempts: 10, err: errTransient, want: worker.Failed()},
		"invalid update":     {err: apperr.Invalid("parse update"), want: worker.Failed()},
		"platform forbidden": {err: &messenger.Error{Status: http.StatusForbidden}, want: worker.Failed()},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, decideInbox(tc.attempts, tc.err))
		})
	}
}
