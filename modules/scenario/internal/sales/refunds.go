package sales

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_sales_api/models"
	"system1/scenario/internal/workflowhttp"
)

// MVP supports one full refund per payment. Both the reservation and the provider
// idempotence key survive a crash between the POST and its response.
func (s *Server) RefundSalesPayment(c echo.Context) error {
	p, err := s.ownedPayment(c)
	if err != nil {
		return err
	}
	if p.Status != "succeeded" {
		return echo.NewHTTPError(409, "Платёж ещё не завершён")
	}
	idem, err := workflowhttp.UUID(c.Request().Header.Get("Idempotency-Key"), "Idempotency-Key")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	var id, existing string
	err = s.db.QueryRow(ctx, `INSERT INTO sales.refunds(payment_id,request_key) VALUES($1,$2)
        ON CONFLICT(payment_id) DO UPDATE SET payment_id=excluded.payment_id RETURNING id,request_key`, p.PaymentId, idem).Scan(&id, &existing)
	if err != nil {
		return err
	}
	if existing != idem {
		return echo.NewHTTPError(409, "Для платежа уже запрошен возврат")
	}
	status, err := s.syncRefund(ctx, p, id)
	if err != nil {
		return echo.NewHTTPError(502, "Статус возврата уточняется").SetInternal(err)
	}
	return c.JSON(200, models.SalesRefund{RefundId: id, Status: status})
}
func (s *Server) syncRefund(ctx context.Context, p payment, id string) (string, error) {
	var status, pid string
	var created time.Time
	err := s.db.QueryRow(ctx, "SELECT status,coalesce(provider_id,''),created FROM sales.refunds WHERE id=$1", id).Scan(&status, &pid, &created)
	if err != nil || status == "succeeded" || status == "canceled" {
		return status, err
	}
	key, err := s.secret(p)
	if err != nil {
		return "", err
	}
	var obj struct {
		ID, Status string
		PaymentID  string `json:"payment_id"`
		Amount     money
	}
	if pid == "" {
		if time.Since(created) >= 23*time.Hour {
			return "", errors.New("refund requires manual reconciliation")
		}
		body, err := json.Marshal(map[string]any{"payment_id": p.providerID, "amount": p.Amount})
		if err != nil {
			return "", err
		}
		err = s.provider.call(ctx, p.connection.ShopID, key, "POST", "/refunds", id, body, &obj)
		if err != nil {
			return "", err
		}
	} else if err = s.provider.call(ctx, p.connection.ShopID, key, "GET", "/refunds/"+url.PathEscape(pid), "", nil, &obj); err != nil {
		return "", err
	}
	if obj.ID == "" || (pid != "" && obj.ID != pid) || obj.PaymentID != p.providerID || obj.Amount.Value != p.Amount.Value || obj.Amount.Currency != p.Amount.Currency || (obj.Status != "pending" && obj.Status != "succeeded" && obj.Status != "canceled") {
		return "", errors.New("refund verification failed")
	}
	_, err = s.db.Exec(ctx, "UPDATE sales.refunds SET status=$2,provider_id=$3 WHERE id=$1 AND status IN ('creating','pending')", id, obj.Status, obj.ID)
	if err != nil {
		return "", err
	}
	err = s.db.QueryRow(ctx, "SELECT status FROM sales.refunds WHERE id=$1", id).Scan(&status)
	return status, err
}
func (s *Server) workRefund(ctx context.Context) (bool, error) {
	var id, paymentID string
	err := s.db.QueryRow(ctx, `UPDATE sales.refunds SET next_check=now()+interval '1 minute' WHERE id=(
        SELECT id FROM sales.refunds WHERE payment_id IN (SELECT p.id FROM sales.payments p JOIN sales.connections c ON c.id=p.connection_id WHERE c.test=$1) AND status IN ('creating','pending') AND next_check<=now() AND
        (provider_id IS NOT NULL OR created>now()-interval '23 hours') ORDER BY next_check LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id,payment_id`, s.test).Scan(&id, &paymentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p, err := scanPayment(s.db.QueryRow(ctx, selectPayment+"WHERE p.id=$1", paymentID))
	if err != nil {
		return true, err
	}
	_, err = s.syncRefund(ctx, p, id)
	return true, err
}
