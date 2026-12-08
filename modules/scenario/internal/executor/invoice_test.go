package executor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"system1/scenario/internal/paymentconfig"
)

func TestInvoiceRetryPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		status, limit, wantCalls int
		retryAfter               string
		wantTimeout              bool
	}{
		{"attempt limit", 503, 3, 3, "", false},
		{"retries disabled", 503, 1, 1, "", false},
		{"permanent error", 400, 3, 1, "", false},
		{"retry after exceeds budget", 429, 3, 1, "5", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Idempotency-Key") != "stable" {
					t.Error("invoice key changed")
				}
				w.Header().Set("Retry-After", tc.retryAfter)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			policy := paymentconfig.InvoicePolicy{MaxAttempts: tc.limit, Timeout: 300 * time.Millisecond, RetryDelay: time.Millisecond}
			_, err := requestInvoice(t.Context(), srv.URL, "token", "stable", []byte("{}"), policy)
			if err == nil || errors.Is(err, context.DeadlineExceeded) != tc.wantTimeout || calls.Load() != int32(tc.wantCalls) {
				t.Fatalf("calls=%d, error=%v", calls.Load(), err)
			}
		})
	}
}
