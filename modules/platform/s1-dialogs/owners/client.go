package owners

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

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const timeout = 3 * time.Second

// Client вызывает сервис владельцев по HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpx.NewClient("owners", timeout, log)}
}

// GetService возвращает сервис владельца, удалённый или несуществующий сервис даёт apperr.NotFound.
func (c *Client) GetService(ctx context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	u := c.baseURL + "/api/owners/service?" + url.Values{"id": {id.String()}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("get service: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("get service: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
		var dto ownersapi.ServiceDto
		if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
			return ownersapi.ServiceDto{}, fmt.Errorf("get service: decode: %w", err)
		}
		return dto, nil
	case http.StatusNotFound:
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	default:
		return ownersapi.ServiceDto{}, fmt.Errorf("get service: unexpected status %d", resp.StatusCode)
	}
}
