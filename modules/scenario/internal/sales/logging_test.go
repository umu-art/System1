package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func checkPaymentLogs(t *testing.T, data []byte, paymentID, runID, finalStatus string) {
	t.Helper()
	counts := map[string]int{}
	var unscheduled bool
	var eventID, refundID string
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if record["event"] == "webhook.receive" && record["outcome"] == "not_scheduled" && record["level"] == "DEBUG" {
			unscheduled = true
		}
		if record["event"] == "reconcile.batch" && record["source"] == "http" && record["http_status"] == 204.0 && record["outcome"] == "completed" {
			counts["reconcile.batch/completed"]++
		}
		if record["payment_id"] != paymentID {
			continue
		}
		if record["run_id"] != runID || record["duration_ms"] == nil {
			t.Fatalf("missing correlation or duration for %v", record["event"])
		}
		event, _ := record["event"].(string)
		outcome, _ := record["outcome"].(string)
		counts[event+"/"+outcome]++
		switch event {
		case "payment.create":
			if outcome == "failed" && (record["phase"] != "sync_payment" || record["upstream_status"] != 502.0) {
				t.Error("unclassified payment creation failure")
			}
		case "webhook.receive":
			if record["status"] != nil {
				t.Error("webhook alone cannot confirm payment")
			}
		case "payment.sync":
			if outcome == "updated" && record["status"] != finalStatus {
				t.Error("incorrect confirmed payment status")
			}
		case "payment.deliver":
			if record["phase"] == "mark_payment_delivered" && record["upstream_status"] == 200.0 && outcome == "failed" {
				counts["failed_after_ack"]++
			}
			id, _ := record["event_id"].(string)
			if id == "" || (eventID != "" && eventID != id) {
				t.Error("missing or unstable delivery event ID")
			}
			eventID = id
			if record["upstream_status"] == 503.0 {
				counts["engine_503"]++
				if record["retry_scheduled"] != (record["attempt"] != 3.0) {
					t.Error("incorrect retry decision")
				}
			}
			if outcome == "exhausted" {
				failure, _ := record["failure"].(map[string]any)
				if record["level"] != "ERROR" || failure["operation_id"] != paymentID || failure["attempt"] != 3.0 || failure["http_status"] != 503.0 {
					t.Error("missing exhausted delivery diagnostics")
				}
			}
		case "refund.request", "refund.sync":
			if finalStatus == "canceled" {
				continue
			}
			id, _ := record["refund_id"].(string)
			if id == "" || (refundID != "" && refundID != id) {
				t.Error("missing or unstable refund ID")
			}
			refundID = id
			if event == "refund.sync" && record["status"] == "succeeded" {
				counts["refunded"]++
			}
		}
	}
	if !unscheduled {
		t.Error("repeated webhook must be distinguished from a scheduled check")
	}
	want := map[string]int{
		"payment.create/failed": 2, "payment.create/reused": 1,
		"payment.sync/updated": 1, "payment.deliver/delivered": 2,
		"webhook.receive/scheduled": 1, "reconcile.batch/completed": 1,
	}
	if finalStatus == "succeeded" {
		want["webhook.receive/scheduled"] = 2
		want["engine_503"] = 3
		want["failed_after_ack"] = 1
		want["payment.deliver/exhausted"] = 1
		want["payment.sync/polling_paused"] = 2
		want["payment.retry/scheduled"] = 3
		want["refund.sync/polling_paused"] = 1
		want["refund.request/failed"] = 1
		want["refunded"] = 1
	}
	for key, n := range want {
		if counts[key] != n {
			t.Errorf("%s: got %d logs, want %d", key, counts[key], n)
		}
	}
}

func TestSalesRequestLogs(t *testing.T) {
	var logs, echoLogs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	s := &Server{}
	e := s.Routes()
	e.Logger.SetOutput(&echoLogs)
	e.GET("/api/sales/test", func(c echo.Context) error {
		requestLog(c, "payment.create")
		return echo.NewHTTPError(502, "unavailable").SetInternal(errors.New("sensitive detail"))
	})
	w := httptest.NewRecorder()
	e.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/sales/test?clientId=private", nil))
	if w.Code != 502 || !strings.Contains(w.Body.String(), "unavailable") {
		t.Fatalf("unexpected error response: %d", w.Code)
	}
	s.logOperation(context.Background(), &operationLog{started: time.Now(), event: "payment.sync", outcome: "unchanged"}, 0, nil)
	var record map[string]any
	if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
		t.Fatalf("want exactly one JSON record: %v", err)
	}
	if record["http_status"] != 502.0 || record["level"] != "ERROR" || echoLogs.Len() != 0 ||
		strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), "sensitive") {
		t.Fatal("duplicate, unsafe or incorrectly classified error")
	}
}
