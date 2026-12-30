package sales

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// One operation belongs to one HTTP request or one claimed row. Only store
// validated IDs and known labels here, never wire payloads or provider URLs.
type operationLog struct {
	started               time.Time
	event, phase, outcome string
	serviceID, runID      string
	paymentID, refundID   string
	eventID, connectionID string
	status, notification  string
	attempt               int
	test                  bool

	upstreamOperation string
	upstreamStatus    int
	upstreamDuration  time.Duration
}

func (op *operationLog) payment(p payment) {
	op.serviceID, op.runID, op.paymentID = p.ServiceId, p.RunId, p.Id
	op.connectionID = p.connection.ID
	op.test = p.connection.Test
}

func (op *operationLog) synced(previous, status string, paused bool) {
	op.status = status
	switch {
	case paused && status == "pending":
		op.outcome = "polling_paused"
	case previous == status:
		op.outcome = "unchanged"
	default:
		op.outcome = "updated"
	}
}

const operationKey = "sales.operation"

func requestLog(c echo.Context, event string) *operationLog {
	op := &operationLog{event: event, phase: "authorize"}
	c.Set(operationKey, op)
	return op
}

func (s *Server) logRequests(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if !strings.HasPrefix(c.Path(), "/api/sales/") && !strings.HasPrefix(c.Path(), "/internal/sales/") {
			return next(c)
		}
		started := time.Now()
		err := next(c)
		if err != nil {
			// Render the standard response without the shared handler's second, raw error log.
			c.Echo().DefaultHTTPErrorHandler(err, c)
		}
		op, _ := c.Get(operationKey).(*operationLog)
		if op == nil {
			op = &operationLog{event: "sales.read", outcome: "read"}
		}
		op.started = started
		s.logOperation(c.Request().Context(), op, c.Response().Status, err)
		return nil
	}
}

func (s *Server) logOperation(ctx context.Context, op *operationLog, code int, err error) {
	level, message := slog.LevelInfo, op.event
	outcome := op.outcome
	attrs := []slog.Attr{slog.String("event", op.event), slog.Bool("test", s.test || op.test), slog.Int64("duration_ms", time.Since(op.started).Milliseconds())}
	if code != 0 {
		attrs = append(attrs, slog.String("source", "http"), slog.Int("http_status", code))
	} else {
		attrs = append(attrs, slog.String("source", "reconcile"), slog.Int("attempt", op.attempt))
	}
	var f *reconcileFailure
	switch {
	case errors.As(err, &f):
		level, outcome = slog.LevelError, "failed"
		op.phase = f.phase
		attrs = append(attrs, slog.Any("failure", f), slog.Bool("retry_scheduled", f.retryScheduled), slog.Int("max_attempts", s.maxWorkerAttempts))
		if f.isOperationError() {
			if f.retryScheduled {
				level, outcome = slog.LevelWarn, "deferred"
			} else {
				message, outcome = "sales reconciliation stopped retrying operation", "exhausted"
				reason := "attempt_limit"
				if f.attempt < s.maxWorkerAttempts {
					reason = "creation_window"
				}
				attrs = append(attrs, slog.String("retry_stop_reason", reason))
			}
		}
	case err != nil:
		level, outcome = slog.LevelError, "failed"
		var httpErr *echo.HTTPError
		if errors.As(err, &httpErr) {
			if httpErr.Code < http.StatusInternalServerError {
				level, outcome = slog.LevelWarn, "rejected"
			}
			err = httpErr.Internal
		}
		if err != nil {
			attrs = append(attrs, slog.Any("failure", failureDetails(nil, err)))
		}
	case outcome == "polling_paused":
		level = slog.LevelWarn
	case outcome == "missing_payment":
		level = slog.LevelError
	case outcome == "unchanged" || outcome == "read" || outcome == "not_scheduled" || outcome == "unsupported":
		level = slog.LevelDebug
	}
	if !slog.Default().Enabled(ctx, level) {
		return
	}
	attrs = append(attrs, slog.String("outcome", outcome))
	add := func(k, v string) {
		if v != "" {
			attrs = append(attrs, slog.String(k, v))
		}
	}
	add("phase", op.phase)
	add("service_id", op.serviceID)
	add("run_id", op.runID)
	add("payment_id", op.paymentID)
	add("refund_id", op.refundID)
	add("event_id", op.eventID)
	add("connection_id", op.connectionID)
	add("notification", op.notification)
	add("status", op.status)
	if op.upstreamOperation != "" {
		add("upstream_operation", op.upstreamOperation)
		attrs = append(attrs, slog.Int64("upstream_duration_ms", op.upstreamDuration.Milliseconds()))
		if op.upstreamStatus != 0 {
			attrs = append(attrs, slog.Int("upstream_status", op.upstreamStatus))
		}
	}
	slog.LogAttrs(ctx, level, message, attrs...)
}
