package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_sales_api/models"
	engine "s1_workflow_engine_api/models"
	"system1/scenario/internal/workflowhttp"
)

func (s *Server) AcceptSalesNotification(c echo.Context) error {
	op := requestLog(c, "webhook.receive")
	op.phase = "validate_notification"
	connection, err := workflowhttp.UUID(c.Param("connectionId"), "connectionId")
	if err != nil {
		return err
	}
	op.connectionID = connection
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
		op.phase = "schedule_payment"
		err = s.db.QueryRow(c.Request().Context(), `UPDATE sales.payments SET next_check=now()
            WHERE connection_id=$1 AND provider_id=$2 AND status='pending' AND attempts=0
            RETURNING id,service_id,run_id`, connection, envelope.Object.Id).Scan(&op.paymentID, &op.serviceID, &op.runID)
	case "refund.succeeded":
		op.phase = "schedule_refund"
		err = s.db.QueryRow(c.Request().Context(), `UPDATE sales.refunds r SET next_check=now()
            FROM sales.payments p WHERE r.payment_id=p.id AND p.connection_id=$1 AND r.provider_id=$2
              AND r.status='pending' AND r.attempts=0
            RETURNING r.id,p.id,p.service_id,p.run_id`, connection, envelope.Object.Id).Scan(&op.refundID, &op.paymentID, &op.serviceID, &op.runID)
	default:
		op.outcome = "unsupported"
		return c.NoContent(200)
	}
	op.notification = envelope.Event
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		op.outcome = "not_scheduled"
	case err != nil:
		return err
	default:
		op.outcome = "scheduled"
	}
	return c.NoContent(200)
}

func (s *Server) RetrySalesPayment(c echo.Context) error {
	op := requestLog(c, "payment.retry")
	p, err := s.ownedPayment(c)
	if err != nil {
		return err
	}
	op.payment(p)
	if c.Param("serviceId") != p.ServiceId {
		return echo.NewHTTPError(404, "Платёж не найден")
	}
	op.phase = "schedule_retry"
	// Only resume a stopped job. Never reset a worker's active lease or retry a provider POST.
	tag, err := s.db.Exec(c.Request().Context(), `
		UPDATE sales.payments p SET attempts=0, next_check=now()
		WHERE p.id=$1 AND `+s.retryCondition(), p.Id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		op.phase = "retry_unavailable"
		return echo.NewHTTPError(409, "Нет остановленной операции для повтора")
	}
	op.outcome = "scheduled"
	return c.NoContent(http.StatusNoContent)
}

// The payment row is also the durable outbox: the terminal status and its stable event ID
// are visible together. A lost acknowledgement results in another delivery of the same event.
func (s *Server) workPayment(ctx context.Context) (bool, error) {
	started := time.Now()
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
	op := &operationLog{started: started, event: "payment.sync", paymentID: id, attempt: attempt}
	err = s.processPayment(ctx, op, retryScheduled)
	s.logOperation(ctx, op, 0, err)
	return true, err
}

func (s *Server) processPayment(ctx context.Context, op *operationLog, retryScheduled bool) error {
	id, attempt := op.paymentID, op.attempt
	p, err := scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", id))
	if err != nil {
		return failedReconcile("load_payment", id, attempt, retryScheduled, err)
	}
	op.payment(p)
	if p.Status != "pending" && p.Status != "creating" {
		op.event, op.eventID, op.status = "payment.deliver", p.eventID, string(p.Status)
	}
	// A reserved invoice or a queued callback may outlive ownership of the service.
	if p.Status != "pending" {
		owner, err := s.serviceOwner(ctx, p.ServiceId, nil)
		if err != nil {
			return failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, err)
		}
		if owner != p.connection.OwnerID {
			return failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, reconcileReason("owner_changed"))
		}
	}
	if p.Status == "pending" || p.Status == "creating" {
		return failedReconcile("sync_payment", id, attempt, retryScheduled, s.syncPayment(ctx, &p, op))
	}
	event := engine.SalesWorkflowEvent{ServiceId: p.ServiceId, PaymentId: id, Id: p.eventID, PaymentStatus: engine.WorkflowPaymentStatus(p.Status)}
	body, err := json.Marshal(event)
	if err != nil {
		return failedReconcile("encode_payment_event", id, attempt, retryScheduled, err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.engineURL+"/api/workflow-engine/payments/"+p.RunId, bytes.NewReader(body))
	if err != nil {
		return failedReconcile("deliver_payment_event", id, attempt, retryScheduled, &upstreamError{dependency: "workflow_engine", reason: "invalid_request"})
	}
	req.Header.Set("Authorization", "Bearer "+s.eventToken)
	req.Header.Set("Content-Type", "application/json")
	op.upstreamOperation = "deliver_payment_event"
	started := time.Now()
	resp, err := s.http.Do(req)
	op.upstreamDuration = time.Since(started)
	if err != nil {
		return failedReconcile("deliver_payment_event", id, attempt, retryScheduled, &upstreamError{dependency: "workflow_engine", reason: workflowhttp.TransportFailure(err)})
	}
	defer resp.Body.Close()
	op.upstreamStatus = resp.StatusCode
	if resp.StatusCode != 200 {
		return failedReconcile("deliver_payment_event", id, attempt, retryScheduled, &upstreamError{dependency: "workflow_engine", reason: "http_status", status: resp.StatusCode})
	}
	tag, err := s.db.Exec(ctx, "UPDATE sales.payments SET delivered=true, attempts=0 WHERE id=$1", id)
	if err != nil {
		return failedReconcile("mark_payment_delivered", id, attempt, retryScheduled, err)
	}
	op.outcome = "delivered"
	if tag.RowsAffected() == 0 {
		op.outcome = "missing_payment"
	}
	return nil
}

// Reconcile processes one scheduled batch. Retry counters and due times live in PostgreSQL.
func (s *Server) Reconcile(ctx context.Context) error {
	const maxRounds = 100
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var firstErr error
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
			if firstErr == nil && (ctx.Err() != nil || !errors.As(err, &failure) || !failure.isOperationError()) {
				firstErr = err
			}
		}
		if !payment && !refund {
			break
		}
	}
	if ctx.Err() != nil {
		return errors.Join(firstErr, failedReconcile("reconcile_batch", "", 0, false, ctx.Err()))
	}
	return firstErr
}
