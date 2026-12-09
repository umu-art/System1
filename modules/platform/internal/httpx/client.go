package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"path"
	"time"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/logx"
)

// NewClient создаёт HTTP-клиент для вызовов сервиса peer, он передаёт X-Request-ID из контекста и пишет каждый вызов в debug-лог.
func NewClient(peer string, timeout time.Duration, log *slog.Logger) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: logTransport{peer: peer, log: log, base: requestIDTransport{base: http.DefaultTransport}},
	}
}

// NewExternalClient создаёт HTTP-клиент для внешнего API peer, он не передаёт X-Request-ID и пишет в лог только последний сегмент пути.
func NewExternalClient(peer string, timeout time.Duration, log *slog.Logger) *http.Client {
	return NewExternalClientWithTransport(peer, timeout, log, http.DefaultTransport)
}

// NewExternalClientWithTransport создаёт внешний HTTP-клиент с указанным базовым транспортом.
func NewExternalClientWithTransport(peer string, timeout time.Duration, log *slog.Logger, base http.RoundTripper) *http.Client {
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: logTransport{peer: peer, log: log, lastSegment: true, base: base},
	}
}

type requestIDTransport struct {
	base http.RoundTripper
}

func (t requestIDTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if id := RequestID(r.Context()); id != "" {
		r = r.Clone(r.Context())
		r.Header.Set(echo.HeaderXRequestID, id)
	}
	return t.base.RoundTrip(r)
}

// logTransport пишет вызов в debug-лог, lastSegment оставляет от пути только последний сегмент, потому что в пути может быть секрет.
type logTransport struct {
	peer        string
	log         *slog.Logger
	lastSegment bool
	base        http.RoundTripper
}

func (t logTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx := r.Context()
	if !t.log.Enabled(ctx, slog.LevelDebug) {
		return t.base.RoundTrip(r)
	}
	start := time.Now()
	resp, err := t.base.RoundTrip(r)
	t.write(ctx, r, resp, err, time.Since(start))
	return resp, err
}

func (t logTransport) write(ctx context.Context, r *http.Request, resp *http.Response, err error, d time.Duration) {
	p := r.URL.Path
	if t.lastSegment {
		p = path.Base(p)
	}
	attrs := []slog.Attr{
		slog.String("peer.service", t.peer),
		slog.String("http.request.method", r.Method),
		slog.String("url.path", p),
		slog.Float64("http.client.request.duration", d.Seconds()),
	}
	if resp != nil {
		attrs = append(attrs, slog.Int("http.response.status_code", resp.StatusCode))
	}
	if err != nil {
		attrs = append(attrs, slog.String("exception.message", err.Error()))
	}
	t.log.LogAttrs(ctx, slog.LevelDebug, logx.EventHTTPClientCall, attrs...)
}
