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
	body                []byte
	created             time.Time
}

const selectPayment = `SELECT p.id,p.service_id,p.run_id,coalesce(p.client_id::text,''),p.order_id,p.request->'amount'->>'value',p.request->'amount'->>'currency',
    p.payment_url,p.status,p.created,coalesce(f.status,''),c.id,c.owner_id,c.shop_id,c.secret,c.test,c.return_url,coalesce(p.provider_id,''),p.event_id,p.provider_request
    FROM sales.payments p JOIN sales.connections c ON c.id=p.connection_id LEFT JOIN sales.refunds f ON f.payment_id=p.id `

func scanPayment(row pgx.Row) (payment, error) {
	var p payment
	err := row.Scan(&p.Id, &p.ServiceId, &p.RunId, &p.ClientId, &p.OrderId, &p.Amount.Value, &p.Amount.Currency, &p.PaymentUrl, &p.Status, &p.created, &p.RefundStatus, &p.connection.ID, &p.connection.OwnerID, &p.connection.ShopID, &p.connection.Secret, &p.connection.Test, &p.connection.ReturnURL, &p.providerID, &p.eventID, &p.body)
	p.CreatedAt = p.created.UTC().Format(time.RFC3339Nano)
	return p, err
}

var positiveRub = regexp.MustCompile(`^(0|[1-9][0-9]{0,9})\.[0-9]{2}$`)

func (s *Server) CreateSalesPayment(c echo.Context) error {
	op := requestLog(c, "payment.create")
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
	ctx := c.Request().Context()
	op.runID, op.serviceID, op.phase = in.RunId, in.ServiceId, "service_owner"
	owner, err := s.serviceOwner(ctx, in.ServiceId, nil)
	if err != nil {
		return err
	}
	op.phase = "store_payment"
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	// Pin the connection and the exact provider payload before any external call.
	providerBody := map[string]any{"amount": in.Amount, "capture": true}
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
        SELECT c.service_id,$2,NULLIF($3,'')::uuid,$4,$5,c.id,$6,$7::jsonb || jsonb_build_object('confirmation',jsonb_build_object('type','redirect','return_url',c.return_url))
        FROM sales.connections c
        WHERE c.service_id=$1 AND c.test=$8 AND c.active AND c.owner_id=$9
        ON CONFLICT(service_id,attempt_id) DO NOTHING`, in.ServiceId, in.RunId, in.ClientId, in.OrderId, key, raw, base, s.test, owner)
	if err != nil {
		return err
	}
	var id string
	var same bool
	err = s.db.QueryRow(ctx, `
        SELECT p.id, p.request = $3::jsonb
        FROM sales.payments p JOIN sales.connections c ON c.id = p.connection_id
        WHERE p.service_id = $1 AND p.attempt_id = $2 AND c.owner_id = $4 AND c.test = $5`, in.ServiceId, key, raw, owner, s.test).Scan(&id, &same)
	if errors.Is(err, pgx.ErrNoRows) {
		op.phase = "no_active_shop"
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
	p, err := scanPayment(s.db.QueryRow(ctx, selectPayment+"WHERE p.id=$1", id))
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
		p, err = scanPayment(s.db.QueryRow(ctx, selectPayment+"WHERE p.id=$1", id))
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
		if !data.Paid {
			return reconcileReason("payment_not_paid")
		}
	case "pending":
		u, err := url.Parse(data.Confirmation.URL)
		if p.providerID == "" && (err != nil || u.Scheme != "https" || u.Host == "") {
			return reconcileReason("missing_payment_confirmation_url")
		}
	case "canceled":
	default:
		return reconcileReason("unexpected_payment_status")
	}
	var paused bool
	err = s.db.QueryRow(ctx, `UPDATE sales.payments SET provider_id=$2,status=$3,attempts=0,payment_url=coalesce(nullif($4,''),payment_url),updated=now(),
        next_check=CASE
            WHEN $3 <> 'pending' THEN now()
            WHEN created + interval '7 days' > now() THEN now() + interval '30 seconds'
        END
        WHERE id=$1 AND status IN ('creating','pending') AND (provider_id IS NULL OR provider_id=$2)
        RETURNING next_check IS NULL`, p.Id, data.ID, data.Status, data.Confirmation.URL).Scan(&paused)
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
	p, err := scanPayment(s.db.QueryRow(c.Request().Context(), selectPayment+`WHERE p.id=$1 AND c.owner_id=$2 AND c.test=$3`, id, owner, s.test))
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
	client := c.QueryParam("clientId")
	if client != "" {
		if _, err := workflowhttp.UUID(client, "clientId"); err != nil {
			return err
		}
	}
	offset := 0
	if v := c.QueryParam("offset"); v != "" {
		offset, err = strconv.Atoi(v)
		if err != nil || offset < 0 {
			return echo.NewHTTPError(400, "Некорректный offset")
		}
	}
	rows, err := s.db.Query(c.Request().Context(), selectPayment+`WHERE p.service_id=$1 AND c.owner_id=$2 AND c.test=$3 AND ($4='' OR p.client_id=NULLIF($4,'')::uuid) ORDER BY p.created DESC,p.id LIMIT 100 OFFSET $5`, id, owner, s.test, client, offset)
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
