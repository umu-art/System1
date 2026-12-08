package source

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

// Client скачивает файлы по ссылкам из запросов на импорт, время скачивания ограничивает контекст.
type Client struct {
	http *http.Client
}

func New(log *slog.Logger) *Client {
	return &Client{http: httpx.NewExternalClient("source", 0, log)}
}

// Open начинает скачивание и возвращает тело ответа и его Content-Type, тело закрывает вызывающий.
func (c *Client) Open(ctx context.Context, url string, headers map[string]string) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("open source: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", apperr.BadGateway("source unavailable", err)
	}
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp.Body, resp.Header.Get("Content-Type"), nil
	}
	_ = resp.Body.Close()
	msg := fmt.Sprintf("source responded %d", resp.StatusCode)
	if resp.StatusCode >= http.StatusBadRequest && resp.StatusCode < http.StatusInternalServerError {
		return nil, "", apperr.Unprocessable(msg)
	}
	return nil, "", apperr.BadGateway(msg, nil)
}
