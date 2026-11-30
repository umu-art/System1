package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/logx"
)

// call вызывает сервер клиентом с X-Request-ID в контексте и возвращает заголовок, который увидел сервер, и запись лога.
func call(t *testing.T, newClient func(*slog.Logger) *http.Client, path string, level slog.Level) (string, string) {
	t.Helper()
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get(echo.HeaderXRequestID)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	var buf bytes.Buffer
	log := slog.New(logx.NewHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level})))
	req, err := http.NewRequestWithContext(WithRequestID(t.Context(), "req-1"), http.MethodPost, srv.URL+path, nil)
	require.NoError(t, err)

	resp, err := newClient(log).Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	return header, buf.String()
}

func TestClientLogsCall(t *testing.T) {
	header, line := call(t, func(log *slog.Logger) *http.Client {
		return NewClient("dialogs", time.Second, log)
	}, "/api/dialogs/message", slog.LevelDebug)

	require.Equal(t, "req-1", header)
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &got))
	require.Equal(t, logx.EventHTTPClientCall, got["msg"])
	require.Equal(t, "dialogs", got["peer.service"])
	require.Equal(t, "/api/dialogs/message", got["url.path"])
	require.InDelta(t, http.StatusAccepted, got["http.response.status_code"], 0)
	require.Equal(t, "req-1", got[requestIDAttr])
}

func TestExternalClientHidesPathAndRequestID(t *testing.T) {
	header, line := call(t, func(log *slog.Logger) *http.Client {
		return NewExternalClient("telegram", time.Second, log)
	}, "/bot123:secret-token/sendMessage", slog.LevelDebug)

	require.Empty(t, header)
	require.NotContains(t, line, "secret-token")
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &got))
	require.Equal(t, "sendMessage", got["url.path"])
}

func TestClientSkipsLogAboveDebug(t *testing.T) {
	_, line := call(t, func(log *slog.Logger) *http.Client {
		return NewClient("dialogs", time.Second, log)
	}, "/api/dialogs/message", slog.LevelInfo)

	require.Empty(t, strings.TrimSpace(line))
}
