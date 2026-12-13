package gateway

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"system1/platform/internal/httpx"
)

const timeout = 10 * time.Second

type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpx.NewClient("channels-gateway", timeout, log)}
}

func (c *Client) DeleteServiceChannels(ctx context.Context, serviceID uuid.UUID) error {
	u := c.baseURL + "/api/channels-gateway/channel/by-service?" + url.Values{"serviceId": {serviceID.String()}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return fmt.Errorf("delete service channels: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("delete service channels: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("delete service channels: unexpected status %d", resp.StatusCode)
	}
	return nil
}
