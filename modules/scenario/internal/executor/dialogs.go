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

func hasParticipant(ctx context.Context, db rowQuerier, serviceID string, recipient participant) (bool, error) {
	var member bool
	err := db.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM dialogs.dialogs d
		JOIN dialogs.dialog_clients dc ON dc.dialog_id = d.id
		JOIN owners.services s ON s.id = d.service_id
		WHERE d.id = $1 AND d.service_id = $2 AND dc.client_id = $3
		  AND d.type = 'private' AND d.status = 'active'
		  AND NOT d.removed AND NOT dc.removed AND NOT s.removed
	)`, recipient.DialogID, serviceID, recipient.ClientID).Scan(&member)
	return member, err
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
