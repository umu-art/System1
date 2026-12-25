package source

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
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
		ExternalFetchHeader: "spoofed",
		"Authorization":     "Bearer secret",
		"connection":        ExternalFetchHeader,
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
		require.Empty(t, h.Get("Connection"))
	}
	require.Equal(t, "Bearer secret", seenHeaders[0].Get("Authorization"))
}
