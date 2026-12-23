package sales

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/labstack/echo/v4"

	"system1/scenario/internal/workflowhttp"
)

type upstreamError struct {
	dependency string
	reason     string
	status     int
}

func (e *upstreamError) Error() string {
	if e.status != 0 {
		return fmt.Sprintf("%s: HTTP %d", e.dependency, e.status)
	}
	return e.dependency + ": " + e.reason
}

type reconcileReason string

func (e reconcileReason) Error() string { return string(e) }

type reconcileFailure struct {
	phase          string
	id             string
	attempt        int
	retryScheduled bool
	cause          error
}

func failedReconcile(phase, id string, attempt int, retryScheduled bool, err error) error {
	if err == nil {
		return nil
	}
	return &reconcileFailure{phase: phase, id: id, attempt: attempt, retryScheduled: retryScheduled, cause: err}
}

func (f *reconcileFailure) isOperationError() bool {
	var upstream *upstreamError
	var ownerLookup *echo.HTTPError
	var reason reconcileReason
	switch {
	case errors.As(f.cause, &upstream):
		if upstream.reason == "invalid_request" {
			return false
		}
		if upstream.dependency == "workflow_engine" || upstream.dependency == "s1-owners" {
			return upstream.status != http.StatusUnauthorized && upstream.status != http.StatusForbidden
		}
		return true
	case errors.As(f.cause, &ownerLookup):
		return ownerLookup.Code != http.StatusUnauthorized && ownerLookup.Code != http.StatusForbidden
	default:
		return errors.As(f.cause, &reason)
	}
}

func (f *reconcileFailure) Error() string {
	return f.LogValue().String()
}

func (f *reconcileFailure) LogValue() slog.Value {
	attrs := []slog.Attr{slog.String("phase", f.phase)}
	if f.id != "" {
		attrs = append(attrs, slog.String("operation_id", f.id), slog.Int("attempt", f.attempt))
	}
	return failureDetails(attrs, f.cause)
}

func failureDetails(attrs []slog.Attr, cause error) slog.Value {
	var upstream *upstreamError
	var database *pgconn.PgError
	var connection *pgconn.ConnectError
	var httpErr *echo.HTTPError
	var reason reconcileReason
	switch {
	case errors.As(cause, &upstream):
		attrs = append(attrs, slog.String("dependency", upstream.dependency), slog.String("reason", upstream.reason))
		if upstream.status != 0 {
			attrs = append(attrs, slog.Int("http_status", upstream.status))
		}
	case errors.Is(cause, context.DeadlineExceeded):
		attrs = append(attrs, slog.String("reason", "timeout"))
	case errors.Is(cause, context.Canceled):
		attrs = append(attrs, slog.String("reason", "canceled"))
	case errors.As(cause, &database):
		attrs = append(attrs, slog.String("dependency", "postgres"), slog.String("sqlstate", database.Code))
	case errors.As(cause, &connection):
		attrs = append(attrs, slog.String("dependency", "postgres"), slog.String("reason", workflowhttp.TransportFailure(cause)))
	case errors.As(cause, &httpErr):
		attrs = append(attrs, slog.String("dependency", "s1-owners"), slog.Int("http_status", httpErr.Code))
	case errors.As(cause, &reason):
		attrs = append(attrs, slog.String("reason", string(reason)))
	default:
		attrs = append(attrs, slog.String("reason", "operation_failed"))
	}
	return slog.GroupValue(attrs...)
}
