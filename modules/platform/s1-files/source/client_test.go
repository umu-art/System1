package source

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
)

func TestClientExternalFetchHeader(t *testing.T) {
	var seenHeaders []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHeaders = append(seenHeaders, r.Header.Clone())
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	c := New(slog.New(slog.DiscardHandler))

	body, ct, err := c.Open(t.Context(), srv.URL+"/redirect", map[string]string{
		"Authorization": "Bearer secret",
	})
	require.NoError(t, err)
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	require.Equal(t, "ok", string(data))
	require.Equal(t, "text/plain", ct)

	require.Len(t, seenHeaders, 2)
	for _, h := range seenHeaders {
		require.Equal(t, ExternalFetchValue, h.Get(ExternalFetchHeader))
	}
	require.Equal(t, "Bearer secret", seenHeaders[0].Get("Authorization"))
}

func TestClientRejectsTransportHeaders(t *testing.T) {
	requested := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requested = true }))
	t.Cleanup(srv.Close)
	c := New(slog.New(slog.DiscardHandler))

	for _, name := range []string{
		"Host", "Content-Length", "Transfer-Encoding", "Connection", "connection", "CoNnEcTiOn", "Upgrade", "Trailer",
		"Proxy-Authorization", ExternalFetchHeader, "x-s1-external-fetch",
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := c.Open(t.Context(), srv.URL, map[string]string{name: "x"})
			appErr, ok := apperr.As(err)
			require.True(t, ok)
			require.Equal(t, apperr.KindInvalid, appErr.Kind)
			require.Contains(t, appErr.Message, name)
		})
	}
	require.False(t, requested)
}

func TestClientRejectsInvalidHeaders(t *testing.T) {
	requested := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requested = true }))
	t.Cleanup(srv.Close)
	c := New(slog.New(slog.DiscardHandler))

	for _, tc := range []struct{ name, header, value string }{
		{"empty name", "", "secret"},
		{"space in name", "connection ", "secret"},
		{"colon in name", ":authority", "secret"},
		{"line break in value", "Authorization", "secret\r\nX-Other: 1"},
		{"control character in value", "Authorization", "secret\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := c.Open(t.Context(), srv.URL, map[string]string{tc.header: tc.value})
			appErr, ok := apperr.As(err)
			require.True(t, ok)
			require.Equal(t, apperr.KindInvalid, appErr.Kind)
			require.NotContains(t, appErr.Message, "secret")
		})
	}
	require.False(t, requested)
}
