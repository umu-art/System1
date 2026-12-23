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
	"system1/scenario/internal/paymentconfig"
	"system1/scenario/internal/workflowhttp"
)

// MVP supports one full refund per payment. Both the reservation and the provider
// idempotence key survive a crash between the POST and its response.
func (s *Server) RefundSalesPayment(c echo.Context) error {
	op := requestLog(c, "refund.request")
	p, err := s.ownedPayment(c)
	if err != nil {
		return err
	}
	op.payment(p)
	if p.RunId == "" || p.providerRefunded || p.refundCheckAt != nil {
		op.phase = "refund_unavailable"
		return echo.NewHTTPError(409, "Полный возврат недоступен")
	}
	if p.Status != "succeeded" {
		op.phase = "payment_not_succeeded"
		return echo.NewHTTPError(409, "Платёж ещё не завершён")
	}
	op.phase = "validate_request"
	idem, err := workflowhttp.UUID(c.Request().Header.Get("Idempotency-Key"), "Idempotency-Key")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	op.phase = "store_refund"
	var id, existing string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := paymentconfig.LockResult(ctx, tx, p.Id); err != nil {
			return err
		}
		// A dashboard notification may have arrived after the owner opened the payment.
		err := tx.QueryRow(ctx, `INSERT INTO sales.refunds(payment_id,request_key)
            SELECT id,$2 FROM sales.payments
            WHERE id=$1 AND refund_check_at IS NULL AND coalesce(provider_refunded_amount,0)=0
            ON CONFLICT(payment_id) DO UPDATE SET payment_id=excluded.payment_id RETURNING id,request_key`, p.Id, idem).Scan(&id, &existing)
		if errors.Is(err, pgx.ErrNoRows) {
			return echo.NewHTTPError(409, "Полный возврат недоступен")
		}
		return err
	})
	if err != nil {
		return err
	}
	op.refundID = id
	if existing != idem {
		op.phase = "idempotency_conflict"
		return echo.NewHTTPError(409, "Для платежа уже запрошен возврат")
	}
	op.phase = "sync_refund"
	status, err := s.syncRefund(ctx, p, op)
	if err != nil {
		return echo.NewHTTPError(502, "Статус возврата уточняется").SetInternal(err)
	}
	op.phase, op.status = "response", status
	if op.outcome == "unchanged" {
		op.outcome = "reused"
	}
	return c.JSON(200, models.SalesRefund{Id: id, Status: models.SalesOperationStatus(status)})
}

func (s *Server) syncRefund(ctx context.Context, p payment, op *operationLog) (string, error) {
	id := op.refundID
	var status, pid string
	var created time.Time
	err := s.db.QueryRow(ctx, "SELECT status,coalesce(provider_id,''),created FROM sales.refunds WHERE id=$1", id).Scan(&status, &pid, &created)
	if err != nil || status == "succeeded" || status == "canceled" {
		op.outcome, op.status = "unchanged", status
		return status, err
	}
	key, err := s.secret(p)
	if err != nil {
		return "", err
	}
	var obj struct {
		providerOperation
		PaymentID string `json:"payment_id"`
	}
	if pid == "" {
		if time.Since(created) >= 23*time.Hour {
			return "", reconcileReason("refund_requires_manual_reconciliation")
		}
		body, err := json.Marshal(map[string]any{"payment_id": p.providerID, "amount": p.Amount})
		if err != nil {
			return "", err
		}
		op.upstreamOperation = "create_refund"
		err = s.provider.call(ctx, op, p.connection.ShopID, key, "POST", "/refunds", id, body, &obj)
		if err != nil {
			return "", err
		}
	} else {
		op.upstreamOperation = "get_refund"
		if err = s.provider.call(ctx, op, p.connection.ShopID, key, "GET", "/refunds/"+url.PathEscape(pid), "", nil, &obj); err != nil {
			return "", err
		}
	}
	if obj.ID == "" || (pid != "" && obj.ID != pid) || obj.PaymentID != p.providerID || obj.Amount.Value != p.Amount.Value || obj.Amount.Currency != string(p.Amount.Currency) || (obj.Status != "pending" && obj.Status != "succeeded" && obj.Status != "canceled") {
		return "", reconcileReason("refund_verification_failed")
	}
	// Wake an undelivered order even if its previous delivery budget was exhausted.
	previous := status
	var paused bool
	err = s.db.QueryRow(ctx, `WITH checked AS (
        UPDATE sales.refunds SET status=$2, provider_id=$3, attempts=0,
        verified_at=now(), provider_created_at=coalesce($4,provider_created_at),
        receipt_registration=coalesce(nullif($5,''),receipt_registration),
        cancellation_party=nullif($6,''), cancellation_reason=nullif($7,''),
        next_check=CASE WHEN $2='pending' AND created + interval '7 days' > now() THEN now() + `+pollDelay+` END
        WHERE id=$1 AND status IN ('creating','pending') AND (provider_id IS NULL OR provider_id=$3)
        RETURNING payment_id,status,next_check
    ), wake AS (
        UPDATE sales.payments p SET attempts=0,next_check=now()
        FROM checked r WHERE p.id=r.payment_id AND NOT p.delivered AND r.status IN ('succeeded','canceled')
    ) SELECT status,next_check IS NULL FROM checked`,
		id, obj.Status, obj.ID, obj.CreatedAt, obj.ReceiptRegistration, obj.Cancellation.Party, obj.Cancellation.Reason).Scan(&status, &paused)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.db.QueryRow(ctx, "SELECT status FROM sales.refunds WHERE id=$1", id).Scan(&status)
		op.outcome, op.status = "unchanged", status
	} else if err == nil {
		op.synced(previous, status, paused)
	}
	return status, err
}

func (s *Server) workRefund(ctx context.Context) (bool, error) {
	started := time.Now()
	var id, paymentID string
	var attempt int
	var retryScheduled bool
	err := s.db.QueryRow(ctx, `
        UPDATE sales.refunds
        SET attempts = attempts + 1,
            next_check = now() + interval '1 minute' * (1 << least(attempts, 7))
        WHERE id = (
            SELECT r.id FROM sales.refunds r
            JOIN sales.payments p ON p.id = r.payment_id
            JOIN sales.connections c ON c.id = p.connection_id
            WHERE (NOT $1 OR c.test) AND r.status IN ('creating', 'pending') AND r.attempts < $2
              AND p.amount>0 AND p.currency='RUB' AND r.next_check <= now()
              AND (r.provider_id IS NOT NULL OR r.created > now() - interval '23 hours')
            ORDER BY r.next_check, r.id
            LIMIT 1 FOR UPDATE OF r SKIP LOCKED
        )
        RETURNING id, payment_id, attempts, attempts < $2 AND (provider_id IS NOT NULL OR next_check < created + interval '23 hours')`,
		s.test, s.maxWorkerAttempts).Scan(&id, &paymentID, &attempt, &retryScheduled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, failedReconcile("claim_refund", "", 0, false, err)
	}
	return true, s.processRefund(ctx, started, id, paymentID, attempt, retryScheduled)
}

func (s *Server) processRefund(ctx context.Context, started time.Time, id, paymentID string, attempt int, retryScheduled bool) error {
	op := &operationLog{started: started, event: "refund.sync", paymentID: paymentID, refundID: id, attempt: attempt}
	p, err := scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", paymentID))
	if err != nil {
		err = failedReconcile("load_refund_payment", id, attempt, retryScheduled, err)
	} else {
		op.payment(p)
		_, err = s.syncRefund(ctx, p, op)
		err = failedReconcile("sync_refund", id, attempt, retryScheduled, err)
	}
	s.logOperation(ctx, op, 0, err)
	return err
}
