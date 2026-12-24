package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/store/sqlc"
	"system1/platform/s1-owners/token"
)

type fakeQueries struct {
	sqlc.Querier
}

type fakeAccessQueries struct {
	role string
	err  error
}

func (f fakeAccessQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, f.err
}

func newTestServer(t *testing.T, accessQueries fakeAccessQueries) (*echo.Echo, *token.Issuer) {
	t.Helper()
	tokens, err := token.NewIssuer("dGVzdC1vd25lcnMtcHJpdmF0ZS1rZXktMzItYnl0ZXM=", time.Hour)
	require.NoError(t, err)
	cfg := Config{
		JWTSecret:      "test-secret",
		OAuthProviders: oauth.Providers{"example": {AuthURL: "https://id.example/authorize"}},
		OAuthCookieTTL: time.Minute,
	}
	db := database{
		queries:       fakeQueries{},
		accessQueries: accessQueries,
		ping:          func(context.Context) error { return nil },
	}
	return newServer(cfg, testutil.DiscardLog(), db, tokens), tokens
}

func TestLoginRequiredRoutes(t *testing.T) {
	e, tokens := newTestServer(t, fakeAccessQueries{err: pgx.ErrNoRows})
	removedUserToken, err := tokens.Issue(uuid.New(), "admin")
	require.NoError(t, err)

	for _, tt := range []struct {
		method string
		target string
	}{
		{http.MethodGet, "/api/owners/me"},
		{http.MethodPut, "/api/owners/me"},
		{http.MethodGet, "/api/owners/context"},

		{http.MethodPost, "/api/owners/owner"},
		{http.MethodGet, "/api/owners/owner"},
		{http.MethodPut, "/api/owners/owner"},
		{http.MethodDelete, "/api/owners/owner"},
		{http.MethodGet, "/api/owners/owner/list"},
		{http.MethodPost, "/api/owners/service"},
		{http.MethodGet, "/api/owners/service"},
		{http.MethodPut, "/api/owners/service"},
		{http.MethodDelete, "/api/owners/service"},
		{http.MethodGet, "/api/owners/service/list"},
	} {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := testutil.Do(t, e, tt.method, tt.target, nil)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "token required")

			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, nil)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: removedUserToken})
			rec = httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "owner not found")
		})
	}
}

func TestPublicRoutes(t *testing.T) {
	e, _ := newTestServer(t, fakeAccessQueries{})

	for _, tt := range []struct {
		method string
		target string
		want   int
	}{
		{http.MethodPost, "/api/owners/auth/code", http.StatusBadRequest},
		{http.MethodPost, "/api/owners/auth/login", http.StatusBadRequest},
		{http.MethodPost, "/api/owners/auth/logout", http.StatusNoContent},
		{http.MethodGet, "/api/owners/oauth/example", http.StatusFound},
		{http.MethodGet, "/api/owners/oauth", http.StatusFound},
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
	} {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := testutil.Do(t, e, tt.method, tt.target, nil)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}
