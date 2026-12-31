package sales

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	"s1_sales_api/models"
	"system1/scenario/internal/workflowhttp"
)

type payment struct {
	models.SalesPayment
	connection          shop
	providerID, eventID string
	providerRefunded    bool
	retryRefund         bool
	refundCheckAt       *time.Time
	body                []byte
	created             time.Time
}

// The list and the guarded UPDATE must agree even if a worker claims the row in between.
func (s *Server) retryPaymentCondition() string {
	return `p.run_id IS NOT NULL AND nullif(p.provider_id,'') IS NOT NULL AND p.status IN ('pending','succeeded','canceled')
        AND (NOT p.delivered OR p.refund_check_at IS NOT NULL)
        AND (p.next_check IS NULL OR (p.attempts >= ` + strconv.Itoa(s.maxWorkerAttempts) + ` AND p.next_check <= now()))
        AND p.amount>0 AND p.currency='RUB'
        AND NOT EXISTS (SELECT FROM sales.refunds r WHERE r.payment_id=p.id AND r.status IN ('creating','pending'))`
}

func (s *Server) retryRefundCondition() string {
	return `p.run_id IS NOT NULL AND nullif(p.provider_id,'') IS NOT NULL AND p.status='succeeded'
        AND p.amount>0 AND p.currency='RUB'
        AND f.status='pending' AND nullif(f.provider_id,'') IS NOT NULL
        AND (f.next_check IS NULL OR (f.attempts >= ` + strconv.Itoa(s.maxWorkerAttempts) + ` AND f.next_check <= now()))`
}

func (s *Server) selectPayment() string {
	return `SELECT p.id,p.service_id,coalesce(p.run_id::text,''),coalesce(p.client_id::text,''),p.order_id,p.amount::text,p.currency,
    CASE WHEN p.status='pending' AND (p.expires_at IS NULL OR p.expires_at>now()) THEN p.payment_url ELSE '' END,
    p.status,p.delivered,(` + s.retryPaymentCondition() + `),(` + s.retryRefundCondition() + `),
    p.created,coalesce(f.status,''),coalesce(p.provider_refunded_amount=p.amount AND p.amount>0,false),p.refund_check_at,c.id,c.owner_id,c.shop_id,c.secret,c.test,c.return_url,coalesce(p.provider_id,''),p.event_id,p.provider_request,
    coalesce(p.provider_request->>'description','')
    FROM sales.payments p JOIN sales.connections c ON c.id=p.connection_id LEFT JOIN sales.refunds f ON f.payment_id=p.id `
}

func scanPayment(row pgx.Row) (payment, error) {
	var p payment
	err := row.Scan(&p.Id, &p.ServiceId, &p.RunId, &p.ClientId, &p.OrderId, &p.Amount.Value, &p.Amount.Currency,
		&p.PaymentUrl, &p.Status, &p.EventDelivered, &p.RetryAvailable, &p.retryRefund, &p.created, &p.RefundStatus, &p.providerRefunded, &p.refundCheckAt,
		&p.connection.ID, &p.connection.OwnerID, &p.connection.ShopID, &p.connection.Secret,
		&p.connection.Test, &p.connection.ReturnURL, &p.providerID, &p.eventID, &p.body, &p.Description)
	p.CreatedAt = p.created.UTC().Format(time.RFC3339Nano)
	p.Test = p.connection.Test
	p.ShopId = p.connection.ShopID
	p.RetryAvailable = p.RetryAvailable || p.retryRefund
	if p.providerRefunded {
		p.RefundStatus = "succeeded"
	} else if p.refundCheckAt != nil {
		p.RefundStatus = "pending"
	}
	return p, err
}

var positiveRub = regexp.MustCompile(`^(0|[1-9][0-9]{0,9})\.[0-9]{2}$`)

func (s *Server) CreateSalesPayment(c echo.Context) error {
	return s.createWorkflowPayment(c, s.test)
}

func (s *Server) CreateSalesWorkflowTestPayment(c echo.Context) error {
	return s.createWorkflowPayment(c, true)
}

func (s *Server) createWorkflowPayment(c echo.Context, test bool) error {
	op := requestLog(c, "payment.create")
	op.test = test
	if err := s.requireEngine(c); err != nil {
		return err
	}
	op.phase = "validate_request"
	key, err := workflowhttp.UUID(c.Request().Header.Get("Idempotency-Key"), "Idempotency-Key")
	if err != nil {
		return err
	}
	var in models.CreateSalesPayment
	if err = workflowhttp.ReadJSON(c, &in); err != nil {
		return err
	}
	for field, value := range map[string]string{"runId": in.RunId, "serviceId": in.ServiceId} {
		if _, err := workflowhttp.UUID(value, field); err != nil {
			return err
		}
	}
	if in.ClientId != "" {
		if _, err := workflowhttp.UUID(in.ClientId, "clientId"); err != nil {
			return err
		}
	}
	if in.OrderId == "" || len(in.OrderId) > 200 || utf8.RuneCountInString(in.Description) > 128 || !positiveRub.MatchString(in.Amount.Value) || in.Amount.Value == "0.00" || in.Amount.Currency != "RUB" {
		return echo.NewHTTPError(400, "Некорректная сумма, валюта или заказ")
	}
	if in.DialogId != "" {
		if _, err := workflowhttp.UUID(in.DialogId, "dialogId"); err != nil {
			return err
		}
	}
	return s.createInvoice(c, op, in, key, test, "")
}

func (s *Server) CreateSalesTestPayment(c echo.Context) error {
	op := requestLog(c, "payment.test")
	op.test = true
	owner, err := s.owner(c)
	if err != nil {
		return err
	}
	service, err := workflowhttp.UUID(c.Param("serviceId"), "serviceId")
	if err != nil {
		return err
	}
	key, err := workflowhttp.UUID(c.Request().Header.Get("Idempotency-Key"), "Idempotency-Key")
	if err != nil {
		return err
	}
	in := models.CreateSalesPayment{ServiceId: service, OrderId: "test-" + key, Description: "Пробная оплата", Amount: models.SalesAmount{Value: "1.00", Currency: "RUB"}}
	return s.createInvoice(c, op, in, key, true, owner)
}

func (s *Server) createInvoice(c echo.Context, op *operationLog, in models.CreateSalesPayment, key string, test bool, trialOwner string) error {
	ctx := c.Request().Context()
	op.runID, op.serviceID, op.phase = in.RunId, in.ServiceId, "service_owner"
	owner, err := serviceOwner(ctx, s.db, in.ServiceId)
	if err != nil {
		return err
	}
	if trialOwner != "" && trialOwner != owner {
		return echo.NewHTTPError(404, "Сервис не найден")
	}
	fallback := s.returnURL(ctx, in)
	op.phase = "store_payment"
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	// Pin the connection and the exact provider payload before any external call.
	metadata := map[string]string{"order_id": in.OrderId}
	if in.ClientId != "" {
		metadata["client_id"] = in.ClientId
	}
	providerBody := map[string]any{"amount": in.Amount, "capture": true, "metadata": metadata}
	if in.Description != "" {
		providerBody["description"] = in.Description
	}
	if len(in.Receipt) > 0 {
		providerBody["receipt"] = in.Receipt
	}
	base, err := json.Marshal(providerBody)
	if err != nil {
		return err
	}
	insert, err := s.db.Exec(ctx, `INSERT INTO sales.payments(service_id,run_id,client_id,order_id,attempt_id,connection_id,request,provider_request)
        SELECT c.service_id,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,c.id,$6,$7::jsonb || jsonb_build_object('confirmation',jsonb_build_object('type','redirect','return_url',coalesce(nullif(c.return_url,''),$10::text)))
        FROM sales.connections c
        WHERE c.service_id=$1 AND c.test=$8 AND c.active AND c.owner_id=$9
        ON CONFLICT(service_id,attempt_id) DO NOTHING`, in.ServiceId, in.RunId, in.ClientId, in.OrderId, key, raw, base, test, owner, fallback)
	if err != nil {
		return err
	}
	var id string
	var same bool
	err = s.db.QueryRow(ctx, `
        SELECT p.id, p.request = $3::jsonb OR (NOT p.request ? 'dialogId' AND p.request = ($3::jsonb - 'dialogId'))
        FROM sales.payments p JOIN sales.connections c ON c.id = p.connection_id
        WHERE p.service_id = $1 AND p.attempt_id = $2 AND c.owner_id = $4 AND c.test = $5`, in.ServiceId, key, raw, owner, test).Scan(&id, &same)
	if errors.Is(err, pgx.ErrNoRows) {
		op.phase = "no_active_shop"
		if test {
			return echo.NewHTTPError(409, "Подключите тестовый магазин ЮKassa для сервиса")
		}
		return echo.NewHTTPError(409, "Подключите магазин ЮKassa для сервиса")
	}
	if err != nil {
		return err
	}
	op.paymentID = id
	if !same {
		op.phase = "idempotency_conflict"
		return echo.NewHTTPError(409, "Ключ уже использован с другими данными")
	}
	p, err := scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", id))
	if err != nil {
		return err
	}
	op.payment(p)
	if p.Status == "creating" {
		op.phase = "sync_payment"
		if err = s.syncPayment(ctx, &p, op); err != nil {
			return echo.NewHTTPError(502, "Не удалось подтвердить создание платежа").SetInternal(err)
		}
		op.phase = "reload_payment"
		p, err = scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", id))
		if err != nil {
			return err
		}
	}
	op.phase, op.outcome, op.status = "response", "created", string(p.Status)
	if insert.RowsAffected() == 0 {
		op.outcome = "reused"
	}
	return c.JSON(200, p.SalesPayment)
}

func (s *Server) secret(p payment) (string, error) {
	b, err := s.box.Open(nil, nil, p.connection.Secret, []byte(p.ServiceId+"/"+p.connection.ShopID))
	if err != nil {
		return "", reconcileReason("cannot_open_shop_credentials")
	}
	return string(b), nil
}

func (s *Server) syncPayment(ctx context.Context, p *payment, op *operationLog) error {
	key, err := s.secret(*p)
	if err != nil {
		return err
	}
	var data providerPayment
	if p.providerID == "" {
		if time.Since(p.created) >= 23*time.Hour {
			return reconcileReason("payment_requires_manual_reconciliation")
		}
		op.upstreamOperation = "create_payment"
		err = s.provider.call(ctx, op, p.connection.ShopID, key, "POST", "/payments", p.Id, p.body, &data)
	} else {
		op.upstreamOperation = "get_payment"
		err = s.provider.call(ctx, op, p.connection.ShopID, key, "GET", "/payments/"+url.PathEscape(p.providerID), "", nil, &data)
	}
	if err != nil {
		return err
	}
	if data.ID == "" || (p.providerID != "" && p.providerID != data.ID) || data.Test == nil || *data.Test != p.connection.Test || data.Recipient.Account != p.connection.ShopID || data.Amount.Value != p.Amount.Value || data.Amount.Currency != string(p.Amount.Currency) {
		return reconcileReason("payment_verification_failed")
	}
	switch data.Status {
	case "succeeded":
		if data.Paid == nil || !*data.Paid {
			return reconcileReason("payment_not_paid")
		}
	case "pending":
		u, err := url.Parse(data.Confirmation.URL)
		if (p.providerID == "" || data.Confirmation.URL != "") && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil) {
			return reconcileReason("missing_payment_confirmation_url")
		}
	case "canceled":
	default:
		return reconcileReason("unexpected_payment_status")
	}
	// Optional reporting fields must not block a verified payment or round an invalid value.
	if !positiveRub.MatchString(data.Income.Value) || len(data.Income.Currency) != 3 {
		data.Income = money{}
	}
	if !positiveRub.MatchString(data.Refunded.Value) || data.Refunded.Currency != data.Amount.Currency {
		if p.refundCheckAt != nil && data.Status == "succeeded" {
			return reconcileReason("missing_refunded_amount")
		}
		data.Refunded = money{}
	}
	if p.Status == "succeeded" && data.Status != "succeeded" {
		return reconcileReason("payment_verification_failed")
	}
	var paused bool
	err = s.db.QueryRow(ctx, `UPDATE sales.payments SET provider_id=$2,status=$3,attempts=0,updated=now(),
        payment_url=CASE WHEN $3='pending' THEN coalesce(nullif($4,''),payment_url) ELSE '' END,
        verified_at=now(), provider_created_at=coalesce($5,provider_created_at),
        captured_at=coalesce($6,captured_at), expires_at=coalesce($7,expires_at),
        paid=coalesce($8,paid), refundable=coalesce($9,refundable),
        payment_method_type=coalesce(nullif($10,''),payment_method_type),
        income_amount=coalesce(nullif($11,'')::numeric,income_amount),
        income_currency=coalesce(nullif($12,''),income_currency),
        provider_refunded_amount=greatest(nullif($13,'')::numeric,provider_refunded_amount),
        refund_check_at=CASE WHEN $3='pending' THEN refund_check_at END,
        receipt_registration=coalesce(nullif($14,''),receipt_registration),
        cancellation_party=nullif($15,''), cancellation_reason=nullif($16,''),
        next_check=CASE
            WHEN $3 <> 'pending' THEN CASE WHEN run_id IS NOT NULL AND NOT delivered THEN now() END
            WHEN created + interval '7 days' > now() THEN now() + `+pollDelay+`
        END
        WHERE id=$1 AND (status IN ('creating','pending') OR (status='succeeded' AND refund_check_at IS NOT NULL))
        AND refund_check_at IS NOT DISTINCT FROM $17::timestamptz AND (provider_id IS NULL OR provider_id=$2)
        RETURNING next_check IS NULL`, p.Id, data.ID, data.Status, data.Confirmation.URL,
		data.CreatedAt, data.CapturedAt, data.ExpiresAt, data.Paid, data.Refundable, data.Method.Type,
		data.Income.Value, data.Income.Currency, data.Refunded.Value, data.ReceiptRegistration,
		data.Cancellation.Party, data.Cancellation.Reason, p.refundCheckAt).Scan(&paused)
	if errors.Is(err, pgx.ErrNoRows) {
		op.outcome = "unchanged"
		return nil
	}
	if err == nil {
		op.synced(string(p.Status), data.Status, paused)
	}
	return err
}

func (s *Server) GetSalesPayment(c echo.Context) error {
	p, err := s.ownedPayment(c)
	if err != nil {
		return err
	}
	op := requestLog(c, "sales.read")
	op.payment(p)
	op.outcome = "read"
	return c.JSON(200, p.SalesPayment)
}

func (s *Server) ownedPayment(c echo.Context) (payment, error) {
	owner, err := s.owner(c)
	if err != nil {
		return payment{}, err
	}
	id, err := workflowhttp.UUID(c.Param("paymentId"), "paymentId")
	if err != nil {
		return payment{}, err
	}
	p, err := scanPayment(s.db.QueryRow(c.Request().Context(), s.selectPayment()+`WHERE p.id=$1 AND c.owner_id=$2 AND (NOT $3 OR c.test) AND p.amount>0 AND p.currency='RUB'`, id, owner, s.test))
	if err != nil {
		return payment{}, storeError(err)
	}
	if err = s.checkServiceOwner(c, p.ServiceId, owner); err != nil {
		return payment{}, err
	}
	return p, nil
}

func (s *Server) ListSalesPayments(c echo.Context) error {
	owner, err := s.owner(c)
	if err != nil {
		return err
	}
	id, err := workflowhttp.UUID(c.QueryParam("serviceId"), "serviceId")
	if err != nil {
		return err
	}
	if err = s.checkServiceOwner(c, id, owner); err != nil {
		return err
	}
	test, err := s.readMode(c)
	if err != nil {
		return err
	}
	client := c.QueryParam("clientId")
	if client != "" {
		if _, err := workflowhttp.UUID(client, "clientId"); err != nil {
			return err
		}
	}
	var pending *bool
	if c.QueryParams().Has("deliveryPending") {
		value := c.QueryParam("deliveryPending")
		if value != "true" && value != "false" {
			return echo.NewHTTPError(400, "Некорректный deliveryPending")
		}
		filter := value == "true"
		pending = &filter
	}
	offset := 0
	if v := c.QueryParam("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil || offset < 0 {
			return echo.NewHTTPError(400, "Некорректный offset")
		}
	}
	rows, err := s.db.Query(c.Request().Context(), s.selectPayment()+`
        WHERE p.service_id=$1 AND p.run_id IS NOT NULL AND p.amount>0 AND p.currency='RUB' AND c.owner_id=$2 AND c.test=$3 AND ($4='' OR p.client_id=NULLIF($4,'')::uuid)
          AND ($6::boolean IS NULL OR (p.status='succeeded' AND NOT p.delivered)=$6)
        ORDER BY p.created DESC,p.id LIMIT 100 OFFSET $5`, id, owner, test, client, offset, pending)
	if err != nil {
		return err
	}
	defer rows.Close()
	list := []models.SalesPayment{}
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return err
		}
		list = append(list, p.SalesPayment)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return c.JSON(200, list)
}
