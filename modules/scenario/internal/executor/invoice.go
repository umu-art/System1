package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"

	sales "s1_sales_api/models"
	"system1/scenario/internal/paymentconfig"
)

var invoiceHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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
	body, err := json.Marshal(sales.CreateSalesPayment{ServiceId: r.ServiceID, RunId: r.ID, OrderId: attempt, ClientId: r.Recipient.ClientID, Amount: spec.Amount, Description: spec.Description, Receipt: spec.Receipt})
	if err != nil {
		return "", err
	}
	policy, err := paymentconfig.Invoice()
	if err != nil {
		return "", err
	}
	out, err := requestInvoice(ctx, endpoint, token, attempt, body, policy)
	if err != nil {
		return "", err
	}
	if out.Id == "" || out.ServiceId != r.ServiceID || out.RunId != r.ID || out.Amount != spec.Amount {
		return "", errors.New("invalid invoice from s1-sales")
	}
	r.Data.Results[id] = map[string]any{"paymentId": out.Id, "paymentUrl": out.PaymentUrl, "amount": map[string]any{"value": out.Amount.Value, "currency": out.Amount.Currency}}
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
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/sales/payments", bytes.NewReader(body))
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
