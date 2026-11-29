package dialogs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/httpx"
)

const timeout = 3 * time.Second

// Client вызывает сервис диалогов по HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpx.NewClient(timeout)}
}

// RemoveDialogs мягко удаляет диалоги, повторный вызов с теми же id безопасен.
func (c *Client) RemoveDialogs(ctx context.Context, ids []uuid.UUID) error {
	req := dialogsapi.RemoveDialogsRequest{DialogIds: make([]string, len(ids))}
	for i, id := range ids {
		req.DialogIds[i] = id.String()
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("remove dialogs: %w", err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/dialogs/dialog/remove-batch", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("remove dialogs: %w", err)
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("remove dialogs: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("remove dialogs: unexpected status %d", resp.StatusCode)
	}
	return nil
}
