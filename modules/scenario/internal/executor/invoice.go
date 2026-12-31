package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	sales "s1_sales_api/models"
	"system1/scenario/internal/paymentconfig"
)

var invoiceHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// A repeat command may arrive between the provider confirmation and delivery to the engine.
func (r *run) paymentReminder(ctx context.Context, tx pgx.Tx) (storedMessage, error) {
	reply := storedMessage{BlockId: r.BlockID, Text: paymentNotice("", "")}
	if uuid.Validate(r.Data.PaymentID) != nil {
		return reply, nil
	}
	var status, refund, amount, description, link string
	var current bool
	err := tx.QueryRow(ctx, `
		SELECT p.status, CASE WHEN p.provider_refunded_amount=p.amount AND p.amount>0 THEN 'succeeded'
               WHEN p.refund_check_at IS NOT NULL THEN 'pending' ELSE coalesce(f.status,'') END,
               coalesce(p.amount::text || ' ' || p.currency,''),
		       coalesce(p.request->>'description',''), p.payment_url,
		       p.attempts=0 AND p.next_check IS NOT NULL AND p.next_check>now()
		          AND (p.expires_at IS NULL OR p.expires_at>now()) AND NOT coalesce(p.paid,false)
		FROM sales.payments p
		JOIN sales.connections c ON c.id=p.connection_id AND c.active
		JOIN owners.services s ON s.id=p.service_id AND s.owner_id=c.owner_id AND NOT s.removed
		JOIN dialogs.dialogs d ON d.service_id=s.id AND d.id=$5 AND d.type='private' AND NOT d.removed AND d.status='active'
		LEFT JOIN sales.refunds f ON f.payment_id=p.id
		WHERE p.id=$1 AND p.run_id=$2 AND p.service_id=$3 AND p.client_id=$4`,
		r.Data.PaymentID, r.ID, r.ServiceID, r.Recipient.ClientID, r.Recipient.DialogID).Scan(&status, &refund, &amount, &description, &link, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return reply, nil
	}
	if err != nil {
		return reply, err
	}
	reply.Text = paymentNotice(status, refund)
	if status == "pending" && refund == "" && current && amount != "" {
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return reply, nil
		}
		reply.Text = invoiceSummary(description, amount)
		reply.Buttons, err = json.Marshal([]map[string]string{{"text": "Продолжить оплату", "url": link}})
		if err != nil {
			return reply, err
		}
	}
	return reply, nil
}

func paymentNotice(status, refund string) string {
	switch {
	case refund == "succeeded":
		return "Возврат по заказу подтверждён."
	case refund == "creating" || refund == "pending":
		return "Ожидаем подтверждение возврата."
	case status == "succeeded":
		return "Оплата получена. Заказ в обработке, повторно оплачивать его не нужно."
	case status == "canceled":
		return "Платёж отменён. Ссылка на оплату больше не действует."
	default:
		return "Заказ сохранён. Ожидаем подтверждение платежа."
	}
}

func invoiceSummary(description, amount string) string {
	if description != "" {
		description += "\n"
	}
	return description + "К оплате " + amount + "."
}

// A replay of create_invoice can return a final status before the run has reached wait_payment.
func (r *run) invoiceLinkText(raw any, link string) string {
	ref, _ := raw.(map[string]any)
	path, _ := ref["ref"].(string)
	id, ok := strings.CutSuffix(path, ".result.paymentUrl")
	if !ok || len(ref) != 1 {
		return ""
	}
	if scope := r.Graph[r.BlockID].Scope; scope != "" {
		id = scope + "/" + id
	}
	invoice, _ := r.Data.Results[id].(map[string]any)
	if r.Graph[id].Type != "create_invoice" || invoice["paymentUrl"] != link {
		return ""
	}
	status, _ := invoice["status"].(string)
	if link == "" && status != "" {
		refund, _ := invoice["refundStatus"].(string)
		return paymentNotice(status, refund)
	}
	amount, _ := invoice["amount"].(map[string]any)
	if link == "" || amount["value"] == nil || amount["currency"] == nil {
		return ""
	}
	description, _ := invoice["description"].(string)
	return invoiceSummary(description, fmt.Sprint(amount["value"], " ", amount["currency"])) + "\n" + link
}

func (r *run) createInvoice(ctx context.Context, id string, p parameters) (string, error) {
	endpoint, token := os.Getenv("SALES_URL"), os.Getenv("SALES_API_TOKEN")
	if endpoint == "" || len(token) < 32 {
		return "", errors.New("Provider is not connected")
	}
	var spec struct {
		Amount      sales.SalesAmount
		Description string
		Receipt     map[string]any
	}
	if err := json.Unmarshal(r.Graph[id].Metadata, &spec); err != nil {
		return "", err
	}
	// A loop may revisit the same block. Replaying the same persisted step must
	// reuse its attempt, while a later visit gets a distinct one.
	attempt := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s/%s/%s/%s/%d", r.ServiceID, r.WorkflowID, r.ID, id, r.Data.Steps))).String()
	body, err := json.Marshal(sales.CreateSalesPayment{ServiceId: r.ServiceID, RunId: r.ID, OrderId: attempt, ClientId: r.Recipient.ClientID, DialogId: r.Recipient.DialogID, Amount: spec.Amount, Description: spec.Description, Receipt: spec.Receipt})
	if err != nil {
		return "", err
	}
	policy, err := paymentconfig.Invoice()
	if err != nil {
		return "", err
	}
	// Use a distinct endpoint so an older sales service cannot issue a live invoice for a test run.
	path := "/internal/sales/payments"
	if r.Data.TestPayments {
		path = "/internal/sales/test-payments"
	}
	out, err := requestInvoice(ctx, endpoint+path, token, attempt, body, policy)
	if err != nil {
		return "", err
	}
	if out.Id == "" || out.ServiceId != r.ServiceID || out.RunId != r.ID || out.ClientId != r.Recipient.ClientID || out.OrderId != attempt || out.Amount != spec.Amount || (r.Data.TestPayments && !out.Test) {
		return "", errors.New("invalid invoice from s1-sales")
	}
	r.Data.Results[id] = map[string]any{
		"paymentId": out.Id, "paymentUrl": out.PaymentUrl, "description": spec.Description,
		"status": string(out.Status), "refundStatus": string(out.RefundStatus),
		"amount": map[string]any{"value": out.Amount.Value, "currency": string(out.Amount.Currency)},
	}
	return p.Next, nil
}

func requestInvoice(ctx context.Context, endpoint, token, key string, body []byte, policy paymentconfig.InvoicePolicy) (sales.SalesPayment, error) {
	ctx, cancel := context.WithTimeout(ctx, policy.Timeout)
	defer cancel()

	var out sales.SalesPayment
	var lastErr error
	delay := policy.RetryDelay
	for attempt := range policy.MaxAttempts {
		if attempt > 0 {
			if err := waitHTTPRetry(ctx, delay); err != nil {
				return out, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return out, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", key)
		resp, err := invoiceHTTP.Do(req)
		delay = policy.RetryDelay
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if !httpIOError(ctx, err, "invoice request failed").retryable {
				return out, err
			}
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusOK {
			var invoice sales.SalesPayment
			err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&invoice)
			resp.Body.Close()
			if err == nil {
				return invoice, nil
			}
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if !httpIOError(ctx, err, "incomplete invoice response").retryable {
				return out, err
			}
			lastErr = err
			continue
		}
		resp.Body.Close()
		lastErr = fmt.Errorf("s1-sales: HTTP %d", resp.StatusCode)
		if !transientHTTPStatus(resp.StatusCode) {
			return out, lastErr
		}
		delay = max(delay, retryAfter(resp.Header.Get("Retry-After"), time.Now()))
	}
	return out, lastErr
}
