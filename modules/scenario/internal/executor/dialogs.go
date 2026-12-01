package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

type dialogsClient struct {
	baseURL string
	http    *http.Client
}

func newDialogsClient(base string) (dialogsClient, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return dialogsClient{}, fmt.Errorf("DIALOGS_URL must be an HTTP(S) base URL")
	}
	return dialogsClient{
		baseURL: strings.TrimRight(u.String(), "/"),
		http:    &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (m *Messaging) checkParticipant(ctx context.Context, recipient participant, serviceID string) error {
	var member bool
	err := m.db.QueryRow(ctx, `SELECT EXISTS (
        SELECT 1 FROM dialogs.dialogs d
        JOIN dialogs.dialog_clients dc ON dc.dialog_id = d.id
        WHERE d.id = $1 AND d.service_id = $2 AND d.type = 'private' AND d.status = 'active'
          AND NOT d.removed AND dc.client_id = $3 AND NOT dc.removed
    )`, recipient.DialogID, serviceID, recipient.ClientID).Scan(&member)
	if err != nil {
		return err
	}
	if !member {
		return echo.NewHTTPError(http.StatusNotFound, "Dialog participant not found")
	}
	return nil
}

func (c dialogsClient) request(ctx context.Context, method, path string, data any, want int, result any) (int, error) {
	var body []byte
	if data != nil {
		var err error
		body, err = json.Marshal(data)
		if err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode == want && result != nil {
		if err := json.NewDecoder(response.Body).Decode(result); err != nil {
			return 0, err
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 16<<10))
	}
	return response.StatusCode, nil
}
