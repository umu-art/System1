package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	var envelope models.SalesNotification
	if err = workflowhttp.ReadJSON(c, &envelope); err != nil {
		return err
	}
	if envelope.Type != "notification" || envelope.Object.Id == "" {
		return echo.NewHTTPError(400)
	}
	if envelope.Event == "payment.succeeded" || envelope.Event == "payment.canceled" {
		// A notification only schedules an authenticated GET. No status is trusted from its body.
		_, err = s.db.Exec(c.Request().Context(), `UPDATE sales.payments SET next_check=now() WHERE connection_id=$1 AND provider_id=$2 AND status='pending'`, connection, envelope.Object.Id)
		if err != nil {
			return err
		}
	}
	return c.NoContent(200)
}

// The payment row is also the durable outbox: the terminal status and its stable event ID
// are visible together. A lost acknowledgement results in another delivery of the same event.
func (s *Server) workPayment(ctx context.Context) (bool, error) {
	var id string
	err := s.db.QueryRow(ctx, `UPDATE sales.payments SET next_check=now()+interval '30 seconds'
        WHERE id=(SELECT id FROM sales.payments WHERE connection_id IN (SELECT id FROM sales.connections WHERE test=$1) AND (status<>'creating' OR created>now()-interval '23 hours') AND NOT delivered AND next_check<=now()
        ORDER BY next_check,id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`, s.test).Scan(&id)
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
	if p.Status == "pending" || p.Status == "creating" {
		return true, s.syncPayment(ctx, &p)
	}
	event := engine.SalesWorkflowEvent{ServiceId: p.ServiceId, PaymentId: id, EventId: p.eventID, PaymentStatus: engine.WorkflowPaymentStatus(p.Status)}
	body, err := json.Marshal(event)
	if err != nil {
		return true, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.engineURL+"/internal/workflow-engine/run/"+p.RunId+"/payment", bytes.NewReader(body))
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
	_, err = s.db.Exec(ctx, "UPDATE sales.payments SET delivered=true WHERE id=$1", id)
	return true, err
}
func (s *Server) RunWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		work, err := s.workPayment(ctx)
		if err != nil {
			slog.Warn("payment reconciliation", "error", err)
		}
		refund, err := s.workRefund(ctx)
		if err != nil {
			slog.Warn("refund reconciliation", "error", err)
		}
		if work || refund {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
