package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"system1/scenario/internal/workflowhttp"
)

type provider struct {
	invoiceHTTP *http.Client
	base        string
	http        *http.Client
}

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type money struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type providerOperation struct {
	ID                  string     `json:"id"`
	Amount              money      `json:"amount"`
	Status              string     `json:"status"`
	CreatedAt           *time.Time `json:"created_at"`
	ReceiptRegistration string     `json:"receipt_registration"`
	Cancellation        struct {
		Party  string `json:"party"`
		Reason string `json:"reason"`
	} `json:"cancellation_details"`
}

type providerPayment struct {
	providerOperation
	Paid       *bool      `json:"paid"`
	Refundable *bool      `json:"refundable"`
	CapturedAt *time.Time `json:"captured_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	Income     money      `json:"income_amount"`
	Refunded   money      `json:"refunded_amount"`
	Method     struct {
		Type string `json:"type"`
	} `json:"payment_method"`
	Test      *bool `json:"test"`
	Recipient struct {
		Account string `json:"account_id"`
	} `json:"recipient"`
	Confirmation struct {
		URL string `json:"confirmation_url"`
	} `json:"confirmation"`
}

type shop struct {
	ID, ShopID, ReturnURL, OwnerID string
	Secret                         []byte
	Test                           bool
}

func (p provider) call(ctx context.Context, op *operationLog, shopID, key, method, path, idem string, body []byte, out any) error {
	started := time.Now()
	defer func() { op.upstreamDuration = time.Since(started) }()
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, bytes.NewReader(body))
	if err != nil {
		return &upstreamError{dependency: "yookassa", reason: "invalid_request"}
	}
	req.SetBasicAuth(shopID, key)
	if idem != "" {
		req.Header.Set("Idempotence-Key", idem)
	}
	req.Header.Set("Content-Type", "application/json")
	client := p.http
	if method == http.MethodPost && path == "/payments" {
		client = p.invoiceHTTP
	}
	resp, err := client.Do(req)
	if err != nil {
		return &upstreamError{dependency: "yookassa", reason: workflowhttp.TransportFailure(err)}
	}
	defer resp.Body.Close()
	op.upstreamStatus = resp.StatusCode
	if resp.StatusCode/100 != 2 {
		return &upstreamError{dependency: "yookassa", reason: "http_status", status: resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return &upstreamError{dependency: "yookassa", reason: "invalid_response"}
	}
	return nil
}
