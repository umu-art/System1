package sales

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type provider struct {
	base string
	http *http.Client
}

func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type money struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type providerPayment struct {
	ID        string `json:"id"`
	Amount    money  `json:"amount"`
	Status    string `json:"status"`
	Paid      bool   `json:"paid"`
	Test      *bool  `json:"test"`
	Recipient struct {
		Account string `json:"account_id"`
	} `json:"recipient"`
	Confirmation struct {
		URL string `json:"confirmation_url"`
	} `json:"confirmation"`
}

type shop struct {
	ID, ShopID, ReturnURL string
	Secret                []byte
	Test                  bool
}

func (p provider) call(ctx context.Context, shopID, key, method, path, idem string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(shopID, key)
	if idem != "" {
		req.Header.Set("Idempotence-Key", idem)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.http.Do(req)
	if err != nil {
		return errors.New("ЮKassa недоступна")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("ЮKassa: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
