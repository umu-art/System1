package service

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/worker"
)

func TestDecideOutbox(t *testing.T) {
	for name, tc := range map[string]struct {
		attempts int
		err      error
		want     worker.Result
	}{
		"success":              {err: nil, want: worker.Done()},
		"transient":            {attempts: 3, err: errTransient, want: worker.RetryIn(8 * time.Second)},
		"retry after honoured": {attempts: 1, err: &messenger.Error{Status: http.StatusTooManyRequests, RetryAfter: 30 * time.Second}, want: worker.RetryIn(30 * time.Second)},
		"retry after short":    {attempts: 2, err: &messenger.Error{Status: http.StatusTooManyRequests, RetryAfter: time.Second}, want: worker.RetryIn(4 * time.Second)},
		"attempts used up":     {attempts: 4, err: errTransient, want: worker.Failed()},
		"result not saved":     {err: fmt.Errorf("%w: %w", errResultNotSaved, errTransient), want: worker.Failed()},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, decideOutbox(tc.attempts, tc.err))
		})
	}
}

func TestResendable(t *testing.T) {
	for name, tc := range map[string]struct {
		attempts   int
		externalID string
		err        error
		want       bool
	}{
		"transient":        {err: errTransient, want: true},
		"last attempt":     {attempts: 4, err: errTransient, want: false},
		"partly sent":      {externalID: "42", err: errTransient, want: false},
		"maybe sent":       {err: fmt.Errorf("%w: %w", messenger.ErrMaybeSent, errTransient), want: false},
		"platform refused": {err: &messenger.Error{Status: http.StatusForbidden}, want: false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, resendable(tc.attempts, tc.externalID, tc.err))
		})
	}
}
