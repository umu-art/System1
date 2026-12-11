package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_sales_api/models"
	engine "s1_workflow_engine_api/models"
	"system1/scenario/internal/workflowhttp"
)

func (s *Server) AcceptSalesNotification(c echo.Context) error {
	connection, err := workflowhttp.UUID(c.Param("connectionId"), "connectionId")
	if err != nil {
		return err
	}
	var envelope models.YookassaSalesNotification
	if err = workflowhttp.ReadJSON(c, &envelope); err != nil {
		return err
	}
	if envelope.Type != "notification" || envelope.Object.Id == "" {
		return echo.NewHTTPError(400)
	}
	switch envelope.Event {
	case "payment.succeeded", "payment.canceled":
		// Notifications only schedule an authenticated GET against the merchant account.
		_, err = s.db.Exec(c.Request().Context(), `UPDATE sales.payments SET next_check=now()
            WHERE connection_id=$1 AND provider_id=$2 AND status='pending' AND attempts=0`, connection, envelope.Object.Id)
	case "refund.succeeded":
		_, err = s.db.Exec(c.Request().Context(), `UPDATE sales.refunds r SET next_check=now()
            FROM sales.payments p WHERE r.payment_id=p.id AND p.connection_id=$1 AND r.provider_id=$2
              AND r.status='pending' AND r.attempts=0`, connection, envelope.Object.Id)
	}
	if err != nil {
		return err
	}
	return c.NoContent(200)
}

// The payment row is also the durable outbox: the terminal status and its stable event ID
// are visible together. A lost acknowledgement results in another delivery of the same event.
func (s *Server) workPayment(ctx context.Context) (bool, error) {
	var id string
	var attempt int
	var retryScheduled bool
	err := s.db.QueryRow(ctx, `
        UPDATE sales.payments
        SET attempts = attempts + 1,
            next_check = now() + interval '30 seconds' * (1 << least(attempts, 7))
        WHERE id = (
            SELECT p.id FROM sales.payments p
            JOIN sales.connections c ON c.id = p.connection_id
            WHERE c.test = $1 AND NOT p.delivered AND p.attempts < $2
              AND p.next_check <= now()
              AND (p.status <> 'creating' OR p.created > now() - interval '23 hours')
            ORDER BY p.next_check, p.id
            LIMIT 1 FOR UPDATE OF p SKIP LOCKED
        )
        RETURNING id, attempts, attempts < $2 AND (status <> 'creating' OR next_check < created + interval '23 hours')`,
		s.test, s.maxWorkerAttempts).Scan(&id, &attempt, &retryScheduled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, failedReconcile("claim_payment", "", 0, false, err)
	}
	p, err := scanPayment(s.db.QueryRow(ctx, selectPayment+"WHERE p.id=$1", id))
	if err != nil {
		return true, failedReconcile("load_payment", id, attempt, false, err)
	}
	// A reserved invoice or a queued callback may outlive ownership of the service.
	if p.Status != "pending" {
		owner, err := s.serviceOwner(ctx, p.ServiceId, nil)
		if err != nil {
			return true, failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, err)
		}
		if owner != p.connection.OwnerID {
			return true, failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, reconcileReason("owner_changed"))
		}
	}
	if p.Status == "pending" || p.Status == "creating" {
		return true, failedReconcile("sync_payment", id, attempt, retryScheduled, s.syncPayment(ctx, &p))
	}
	event := engine.SalesWorkflowEvent{ServiceId: p.ServiceId, PaymentId: id, Id: p.eventID, PaymentStatus: engine.WorkflowPaymentStatus(p.Status)}
	body, err := json.Marshal(event)
	if err != nil {
		return true, failedReconcile("encode_payment_event", id, attempt, false, err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.engineURL+"/api/workflow-engine/payments/"+p.RunId, bytes.NewReader(body))
	if err != nil {
		return true, failedReconcile("deliver_payment_event", id, attempt, false, &upstreamError{dependency: "workflow_engine", reason: "invalid_request"})
	}
	req.Header.Set("Authorization", "Bearer "+s.eventToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return true, failedReconcile("deliver_payment_event", id, attempt, retryScheduled, &upstreamError{dependency: "workflow_engine", reason: workflowhttp.TransportFailure(err)})
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return true, failedReconcile("deliver_payment_event", id, attempt, retryScheduled, &upstreamError{dependency: "workflow_engine", reason: "http_status", status: resp.StatusCode})
	}
	_, err = s.db.Exec(ctx, "UPDATE sales.payments SET delivered=true, attempts=0 WHERE id=$1", id)
	return true, failedReconcile("mark_payment_delivered", id, attempt, false, err)
}

// Reconcile processes one scheduled batch. Retry counters and due times live in PostgreSQL.
func (s *Server) Reconcile(ctx context.Context) error {
	const maxRounds = 100
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var firstErr error
	var firstRetry *reconcileFailure
	var deferred int
	for range maxRounds {
		if ctx.Err() != nil {
			break
		}
		payment, paymentErr := s.workPayment(ctx)
		refund, refundErr := s.workRefund(ctx)
		for _, err := range []error{paymentErr, refundErr} {
			if err == nil {
				continue
			}
			var failure *reconcileFailure
			if ctx.Err() != nil || !errors.As(err, &failure) || !failure.isOperationError() {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if !failure.retryScheduled {
				slog.ErrorContext(ctx, "sales reconciliation stopped retrying operation",
					"max_attempts", s.maxWorkerAttempts, "failure", failure)
				continue
			}
			deferred++
			if firstRetry == nil {
				firstRetry = failure
			}
		}
		if !payment && !refund {
			break
		}
	}
	if deferred > 0 {
		slog.WarnContext(ctx, "sales reconciliation deferred operations",
			"deferred_count", deferred, "max_attempts", s.maxWorkerAttempts, "first_failure", firstRetry)
	}
	if ctx.Err() != nil {
		return errors.Join(firstErr, failedReconcile("reconcile_batch", "", 0, false, ctx.Err()))
	}
	return firstErr
}
