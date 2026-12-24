package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

type fakeQueries struct {
	sqlc.Querier
}

type fakePublisher struct{}

func (fakePublisher) Publish(context.Context, string, string, []byte) error {
	return nil
}

var internalRoutes = []struct {
	method, path string
}{
	{http.MethodPost, "/internal/dialogs/client"},
	{http.MethodPut, "/internal/dialogs/client"},
	{http.MethodPost, "/internal/dialogs/dialog"},
	{http.MethodPost, "/internal/dialogs/dialog/client-blocked"},
	{http.MethodPost, "/internal/dialogs/dialog/client-unblocked"},
	{http.MethodPost, "/internal/dialogs/dialog/remove-batch"},
	{http.MethodPost, "/internal/dialogs/message"},
	{http.MethodPost, "/internal/dialogs/message/delivery"},
	{http.MethodPost, "/internal/dialogs/message/take"},
	{http.MethodPost, "/internal/dialogs/message/processed"},
}

func newTestServer(t *testing.T) *echo.Echo {
	t.Helper()
	q := fakeQueries{}
	db := database{
		queries: q,
		tx:      func(_ context.Context, fn func(sqlc.Querier) error) error { return fn(q) },
		ping:    func(context.Context) error { return nil },
	}
	return newServer(Config{}, testutil.DiscardLog(), db, fakePublisher{})
}

func TestInternalRoutesWithoutToken(t *testing.T) {
	e := newTestServer(t)

	for _, r := range internalRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, map[string]any{})

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestHealthRoutes(t *testing.T) {
	e := newTestServer(t)

	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			rec := testutil.Do(t, e, http.MethodGet, path, nil)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}
