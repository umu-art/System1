package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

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
        RETURNING id`, s.test, s.maxWorkerAttempts).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p, err := scanPayment(s.db.QueryRow(ctx, selectPayment+"WHERE p.id=$1", id))
	if err != nil {
		return true, err
	}
	// A reserved invoice or a queued callback may outlive ownership of the service.
	if p.Status != "pending" {
		owner, err := s.serviceOwner(ctx, p.ServiceId, nil)
		if err != nil {
			return true, err
		}
		if owner != p.connection.OwnerID {
			return true, fmt.Errorf("service owner changed for payment %s", id)
		}
	}
	if p.Status == "pending" || p.Status == "creating" {
		return true, s.syncPayment(ctx, &p)
	}
	event := engine.SalesWorkflowEvent{ServiceId: p.ServiceId, PaymentId: id, Id: p.eventID, PaymentStatus: engine.WorkflowPaymentStatus(p.Status)}
	body, err := json.Marshal(event)
	if err != nil {
		return true, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.engineURL+"/api/workflow-engine/payments/"+p.RunId, bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	req.Header.Set("Authorization", "Bearer "+s.eventToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return true, fmt.Errorf("workflow event for payment %s: HTTP %d", id, resp.StatusCode)
	}
	_, err = s.db.Exec(ctx, "UPDATE sales.payments SET delivered=true, attempts=0 WHERE id=$1", id)
	return true, err
}

// Reconcile processes one scheduled batch. Retry counters and due times live in PostgreSQL.
func (s *Server) Reconcile(ctx context.Context) error {
	const maxRounds = 100
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	var firstErr error
	for range maxRounds {
		if err := ctx.Err(); err != nil {
			return errors.Join(firstErr, err)
		}
		payment, paymentErr := s.workPayment(ctx)
		refund, refundErr := s.workRefund(ctx)
		if firstErr == nil {
			firstErr = errors.Join(paymentErr, refundErr)
		}
		if !payment && !refund {
			break
		}
	}
	return firstErr
}
