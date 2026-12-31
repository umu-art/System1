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
	"system1/scenario/internal/paymentconfig"
	"system1/scenario/internal/workflowhttp"
)

// A pending response resets the error counter, so slow down by age instead.
const pollDelay = `CASE
        WHEN created > now() - interval '5 minutes' THEN interval '1 minute'
        WHEN created > now() - interval '1 hour' THEN interval '5 minutes'
        WHEN created > now() - interval '1 day' THEN interval '30 minutes'
        ELSE interval '6 hours' END`

func (s *Server) ReconcileSales(c echo.Context) error {
	op := requestLog(c, "reconcile.batch")
	if err := s.requireEngine(c); err != nil {
		return err
	}
	op.phase = "reconcile"
	if err := s.Reconcile(c.Request().Context()); err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Ошибка сверки").SetInternal(err)
	}
	op.outcome = "completed"
	return c.NoContent(http.StatusNoContent)
}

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
	ctx, cancel := context.WithTimeout(c.Request().Context(), 6*time.Second)
	defer cancel()
	// Share only concurrent copies. A later retry must still run after a failed GET.
	key, _ := json.Marshal([4]string{connection, envelope.Event, envelope.Object.Id, envelope.Object.PaymentId})
	result, err, _ := s.notifications.Do(string(key), func() (any, error) {
		err := s.verifyNotification(ctx, op, envelope)
		return *op, err
	})
	*op = result.(operationLog)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Сверка не завершена").SetInternal(err)
	}
	return c.NoContent(http.StatusOK)
}

func (s *Server) verifyNotification(ctx context.Context, op *operationLog, envelope models.YookassaSalesNotification) error {
	var err error
	// A notification requests a fresh GET independently of the polling budget.
	// Leave a due time in PostgreSQL in case the immediate request is interrupted.
	switch envelope.Event {
	case "payment.succeeded", "payment.canceled":
		op.phase = "schedule_payment"
		err = s.db.QueryRow(ctx, `UPDATE sales.payments p SET attempts=0,next_check=now()+interval '1 minute'
            FROM sales.connections c WHERE c.id=p.connection_id AND c.id=$1 AND p.provider_id=$2
            AND (NOT $3 OR c.test) AND p.status='pending' AND p.amount>0 AND p.currency='RUB'
            RETURNING p.id,p.service_id,coalesce(p.run_id::text,''),c.test`,
			op.connectionID, envelope.Object.Id, s.test).Scan(&op.paymentID, &op.serviceID, &op.runID, &op.test)
	case "refund.succeeded":
		op.phase = "schedule_refund"
		err = s.db.QueryRow(ctx, `UPDATE sales.refunds r SET attempts=0,next_check=now()+interval '1 minute'
            FROM sales.payments p JOIN sales.connections c ON c.id=p.connection_id
            WHERE r.payment_id=p.id AND c.id=$1 AND r.provider_id=$2 AND (NOT $3 OR c.test)
            AND r.status='pending' AND p.amount>0 AND p.currency='RUB'
            RETURNING r.id,p.id,p.service_id,p.run_id,c.test`,
			op.connectionID, envelope.Object.Id, s.test).Scan(&op.refundID, &op.paymentID, &op.serviceID, &op.runID, &op.test)
		if errors.Is(err, pgx.ErrNoRows) && envelope.Object.PaymentId != "" {
			op.phase = "check_external_refund"
			err = s.scheduleExternalRefund(ctx, op, envelope.Object.PaymentId, envelope.Object.Id)
		}
	default:
		op.outcome = "unsupported"
		return nil
	}
	op.notification = envelope.Event
	if errors.Is(err, pgx.ErrNoRows) {
		op.outcome = "not_scheduled"
		return nil
	}
	if err != nil {
		return err
	}
	op.outcome = "scheduled"
	if op.refundID != "" {
		err = s.processRefund(ctx, time.Now(), op.refundID, op.paymentID, 1, true)
	} else {
		err = s.runPayment(ctx, time.Now(), op.paymentID, 1, true)
	}
	if err == nil && op.runID != "" {
		_, err = s.claimPayment(ctx, op.paymentID)
	}
	return err
}

// A refund made in the merchant dashboard has no local reservation. Block
// delivery until the shop reports the aggregate refunded amount on the payment.
func (s *Server) scheduleExternalRefund(ctx context.Context, op *operationLog, providerPayment, providerRefund string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM sales.payments
            WHERE connection_id=$1 AND provider_id=$2 AND run_id IS NOT NULL`,
			op.connectionID, providerPayment).Scan(&op.paymentID)
		if err != nil {
			return err
		}
		if err := paymentconfig.LockResult(ctx, tx, op.paymentID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE sales.payments p
            SET refund_check_at=clock_timestamp(), attempts=0, next_check=now()+interval '1 minute'
            FROM sales.connections c
            WHERE p.id=$1 AND c.id=p.connection_id AND (NOT $2 OR c.test)
              AND p.status IN ('pending','succeeded') AND p.amount>0 AND p.currency='RUB'
              AND coalesce(p.provider_refunded_amount,0)<p.amount
              AND NOT EXISTS (SELECT FROM sales.refunds r WHERE r.payment_id=p.id AND (r.provider_id=$3 OR r.status='succeeded'))
            RETURNING p.service_id,p.run_id,c.test`, op.paymentID, s.test, providerRefund).Scan(&op.serviceID, &op.runID, &op.test)
	})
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
	// A local refund has its own polling budget. Dashboard refunds use the payment GET.
	ctx := c.Request().Context()
	const owned = ` AND EXISTS (SELECT FROM owners.services s WHERE s.id=p.service_id AND s.owner_id=$2 AND NOT s.removed)`
	if p.retryRefund {
		op.phase = "schedule_refund_check"
		err = s.db.QueryRow(ctx, `
			UPDATE sales.refunds f SET attempts=0, next_check=now()
			FROM sales.payments p WHERE p.id=$1 AND f.payment_id=p.id AND `+
			s.retryRefundCondition()+owned+" RETURNING f.id", p.Id, p.connection.OwnerID).Scan(&op.refundID)
	} else {
		op.phase = "schedule_retry"
		err = s.db.QueryRow(ctx, `
			UPDATE sales.payments p SET attempts=0, next_check=now()
			WHERE p.id=$1 AND `+s.retryPaymentCondition()+owned+" RETURNING p.id", p.Id, p.connection.OwnerID).Scan(&op.paymentID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		op.phase = "retry_unavailable"
		return echo.NewHTTPError(409, "Нет остановленной операции для повтора")
	}
	if err != nil {
		return err
	}
	op.outcome = "scheduled"
	return c.NoContent(http.StatusNoContent)
}

// The payment row is also the durable outbox: the terminal status and its stable event ID
// are visible together. A lost acknowledgement results in another delivery of the same event.
func (s *Server) workPayment(ctx context.Context) (bool, error) {
	return s.claimPayment(ctx, "")
}

func (s *Server) claimPayment(ctx context.Context, terminalID string) (bool, error) {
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
            WHERE (NOT $1 OR c.test) AND (NOT p.delivered OR p.refund_check_at IS NOT NULL) AND p.attempts < $2
              AND p.amount>0 AND p.currency='RUB'
              AND ($3='' OR (p.id=nullif($3,'')::uuid AND p.status IN ('succeeded','canceled')))
              AND (p.run_id IS NOT NULL OR p.status IN ('creating','pending'))
              AND NOT EXISTS (SELECT FROM sales.refunds f WHERE f.payment_id=p.id AND f.status IN ('creating','pending'))
              AND p.next_check <= now()
              AND (p.status <> 'creating' OR p.created > now() - interval '23 hours')
            ORDER BY p.next_check, p.id
            LIMIT 1 FOR UPDATE OF p SKIP LOCKED
        )
        RETURNING id, attempts, attempts < $2 AND (status <> 'creating' OR next_check < created + interval '23 hours')`,
		s.test, s.maxWorkerAttempts, terminalID).Scan(&id, &attempt, &retryScheduled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, failedReconcile("claim_payment", "", 0, false, err)
	}
	return true, s.runPayment(ctx, started, id, attempt, retryScheduled)
}

func (s *Server) runPayment(ctx context.Context, started time.Time, id string, attempt int, retryScheduled bool) error {
	op := &operationLog{started: started, event: "payment.sync", paymentID: id, attempt: attempt}
	err := s.processPayment(ctx, op, retryScheduled)
	s.logOperation(ctx, op, 0, err)
	return err
}

func (s *Server) processPayment(ctx context.Context, op *operationLog, retryScheduled bool) error {
	id, attempt := op.paymentID, op.attempt
	p, err := scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", id))
	if err != nil {
		return failedReconcile("load_payment", id, attempt, retryScheduled, err)
	}
	op.payment(p)
	if p.Status != "pending" && p.Status != "creating" && p.refundCheckAt == nil {
		op.event, op.eventID, op.status = "payment.deliver", p.eventID, string(p.Status)
	}
	// A reserved invoice or a queued callback may outlive ownership of the service.
	if p.Status != "pending" {
		owner, err := serviceOwner(ctx, s.db, p.ServiceId)
		if err != nil {
			return failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, err)
		}
		if owner != p.connection.OwnerID {
			return failedReconcile("lookup_payment_owner", id, attempt, retryScheduled, reconcileReason("owner_changed"))
		}
	}
	if p.Status == "pending" || p.Status == "creating" || p.refundCheckAt != nil {
		return failedReconcile("sync_payment", id, attempt, retryScheduled, s.syncPayment(ctx, &p, op))
	}
	// Another worker can finish a dashboard refund check after we claim the payment.
	if p.EventDelivered || p.RunId == "" || p.RefundStatus == "creating" || p.RefundStatus == "pending" {
		op.outcome = "unchanged"
		return nil
	}
	if p.RefundStatus == "succeeded" {
		op.status = "refunded"
	}
	event := engine.SalesWorkflowEvent{ServiceId: p.ServiceId, PaymentId: id, Id: p.eventID, PaymentStatus: engine.WorkflowPaymentStatus(op.status)}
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
			if firstErr == nil {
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
