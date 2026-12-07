package dialogs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const timeout = 3 * time.Second

// Client вызывает сервис диалогов по HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpx.NewClient("dialogs", timeout, log)}
}

// GetDialog возвращает диалог сервиса, удалённый или несуществующий диалог даёт apperr.NotFound.
func (c *Client) GetDialog(ctx context.Context, id, serviceID uuid.UUID) (dialogsapi.DialogDto, error) {
	u := c.baseURL + "/api/dialogs/dialog?" + url.Values{"id": {id.String()}, "serviceId": {serviceID.String()}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var dto dialogsapi.DialogDto
		if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
			return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: decode: %w", err)
		}
		return dto, nil
	case http.StatusNotFound:
		return dialogsapi.DialogDto{}, apperr.NotFound("dialog not found")
	default:
		return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: unexpected status %d", resp.StatusCode)
	}
}
