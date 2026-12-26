package source

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"golang.org/x/net/http/httpguts"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const (
	// ExternalFetchHeader помечает исходящие запросы импорта файлов для фильтрации на уровне Istio.
	ExternalFetchHeader = "X-S1-External-Fetch"
	ExternalFetchValue  = "s1-files"
)

// Client скачивает файлы по ссылкам из запросов на импорт, время скачивания ограничивает контекст.
type Client struct {
	http *http.Client
}

func New(log *slog.Logger) *Client {
	return &Client{http: httpx.NewExternalClientWithTransport("source", 0, log, markerTransport{base: http.DefaultTransport})}
}

type markerTransport struct {
	base http.RoundTripper
}

func (t markerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(ExternalFetchHeader, ExternalFetchValue)
	return t.base.RoundTrip(r)
}

// Open начинает скачивание и возвращает тело ответа и его Content-Type, тело закрывает вызывающий.
func (c *Client) Open(ctx context.Context, url string, headers map[string]string) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", fmt.Errorf("open source: %w", err)
	}
	for name, value := range headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, "", apperr.Invalid(fmt.Sprintf("source header name %q is invalid", name))
		}
		if !httpguts.ValidHeaderFieldValue(value) {
			return nil, "", apperr.Invalid(fmt.Sprintf("source header %q has an invalid value", name))
		}
		if isTransportHeader(name) {
			return nil, "", apperr.Invalid(fmt.Sprintf("source header %q is not allowed", name))
		}
		req.Header.Set(name, value)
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

func isTransportHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Proxy-Authorization", ExternalFetchHeader:
		return true
	}
	return false
}
