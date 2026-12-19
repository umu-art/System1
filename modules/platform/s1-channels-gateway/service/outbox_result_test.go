package service

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

func TestDecideOutbox(t *testing.T) {
	sentID := "42"
	sending := sqlc.ClaimOutboxRow{}
	reporting := sqlc.ClaimOutboxRow{SentExternalID: &sentID}
	for name, tc := range map[string]struct {
		row      sqlc.ClaimOutboxRow
		attempts int
		err      error
		want     worker.Result
	}{
		"success":                   {row: sending, err: nil, want: worker.Done()},
		"send transient":            {row: sending, attempts: 3, err: errTransient, want: worker.RetryIn(8 * time.Second)},
		"send retry after honoured": {row: sending, attempts: 1, err: &messenger.Error{Status: http.StatusTooManyRequests, RetryAfter: 30 * time.Second}, want: worker.RetryIn(30 * time.Second)},
		"send retry after short":    {row: sending, attempts: 2, err: &messenger.Error{Status: http.StatusTooManyRequests, RetryAfter: time.Second}, want: worker.RetryIn(4 * time.Second)},
		"send attempts used up":     {row: sending, attempts: 4, err: errTransient, want: worker.Failed()},
		"report transient":          {row: reporting, attempts: 4, err: errTransient, want: worker.RetryIn(16 * time.Second)},
		"report after send failed":  {row: sqlc.ClaimOutboxRow{SendFailed: true}, attempts: 9, err: errTransient, want: worker.RetryIn(time.Minute)},
		"report attempts used up":   {row: reporting, attempts: 10, err: errTransient, want: worker.Failed()},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, decideOutbox(queue.OutboxJob{Attempts: tc.attempts, Row: tc.row}, tc.err))
		})
	}
}

func TestDecideUnsaved(t *testing.T) {
	require.Equal(t, worker.Done(), decideUnsaved(nil))
	require.Equal(t, worker.Failed(), decideUnsaved(errTransient))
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
