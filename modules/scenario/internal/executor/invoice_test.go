package executor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"system1/scenario/internal/paymentconfig"
)

func TestInvoiceAlreadyClosedBeforeWait(t *testing.T) {
	for status, want := range map[string]string{"succeeded": "Оплата получена", "canceled": "Платёж отменён", "pending": "Ожидаем подтверждение"} {
		for _, raw := range []string{
			`{"text":{"ref":"order.invoice.result.paymentUrl"},"next":"wait"}`,
			`{"text":"Оплатите","buttons":[{"text":"Оплата","url":{"ref":"order.invoice.result.paymentUrl"}}],"next":"wait"}`,
		} {
			r := newRun("run", "workflow", "link", graph{
				"order.invoice": {Type: "create_invoice"},
				"link":          {Type: "send_message", Metadata: json.RawMessage(raw)},
				"wait":          {Type: "wait_payment", Metadata: json.RawMessage(`{"paymentId":{"ref":"order.invoice.result.paymentId"}}`)},
			})
			r.Data.Results["order.invoice"] = map[string]any{"paymentId": "p", "paymentUrl": "", "status": status}
			r.advance(t.Context(), "")
			if r.Status != waitingPayment || r.Data.PaymentID != "p" || len(r.Data.Messages) != 1 ||
				len(r.Data.Messages[0].Buttons) != 0 || !strings.Contains(r.Data.Messages[0].Text, want) {
				t.Fatalf("status %s, input %s, result %+v", status, raw, r.Data)
			}
		}
	}
}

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
