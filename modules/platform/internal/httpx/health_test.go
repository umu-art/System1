package httpx_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
)

func TestHealthz(t *testing.T) {
	e := httpx.New(slog.New(slog.DiscardHandler))
	httpx.Health(e, "s1-test", "test", func(context.Context) error { return errors.New("down") })

	rec := testutil.Do(t, e, http.MethodGet, "/healthz", nil)

	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"service":"s1-test","env":"test"}`, rec.Body.String())
}

func TestReadyz(t *testing.T) {
	for name, tt := range map[string]struct {
		check error
		code  int
	}{
		"зависимости готовы":    {nil, http.StatusOK},
		"зависимость не готова": {errors.New("connection refused"), http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			e := httpx.New(slog.New(slog.DiscardHandler))
			httpx.Health(e, "s1-test", "test", func(context.Context) error { return tt.check })

			rec := testutil.Do(t, e, http.MethodGet, "/readyz", nil)

			require.Equal(t, tt.code, rec.Code)
			require.NotContains(t, rec.Body.String(), "connection refused")
		})
	}
}
