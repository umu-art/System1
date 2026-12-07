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
)

var invoiceHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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
	for retry := 0; retry < 2; retry++ {
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/api/sales/payments", bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", attempt)
		resp, err := invoiceHTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			if resp.StatusCode >= 500 {
				continue
			}
			return "", fmt.Errorf("s1-sales: HTTP %d", resp.StatusCode)
		}
		var out sales.SalesPayment
		err = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&out)
		resp.Body.Close()
		if err != nil || out.PaymentId == "" || out.ServiceId != r.ServiceID || out.RunId != r.ID || out.Amount != spec.Amount {
			return "", errors.New("Invalid invoice from s1-sales")
		}
		r.Data.Results[id] = map[string]any{"paymentId": out.PaymentId, "paymentUrl": out.PaymentUrl, "amount": map[string]any{"value": out.Amount.Value, "currency": out.Amount.Currency}}
		return p.Next, nil
	}
	return "", errors.New("s1-sales could not confirm invoice creation")
}
