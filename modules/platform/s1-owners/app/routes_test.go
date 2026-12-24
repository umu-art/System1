package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/token"
)

func TestRoutesAuth(t *testing.T) {
	tests := []struct {
		method string
		target string
		want   int
	}{
		{http.MethodGet, "/api/owners/me", http.StatusUnauthorized},
		{http.MethodPut, "/api/owners/me", http.StatusUnauthorized},
		{http.MethodGet, "/api/owners/context", http.StatusUnauthorized},

		{http.MethodPost, "/api/owners/auth/code", http.StatusBadRequest},
		{http.MethodPost, "/api/owners/auth/login", http.StatusBadRequest},
		{http.MethodPost, "/api/owners/auth/logout", http.StatusNoContent},
		{http.MethodGet, "/api/owners/oauth/example", http.StatusFound},
		{http.MethodGet, "/api/owners/oauth", http.StatusFound},

		{http.MethodGet, "/api/owners/owner/list?page=x", http.StatusBadRequest},
		{http.MethodGet, "/api/owners/service/list?page=x", http.StatusBadRequest},
	}
	pool, err := pgxpool.New(t.Context(), "postgres://localhost/unused")
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	tokens, err := token.NewIssuer("dGVzdC1vd25lcnMtcHJpdmF0ZS1rZXktMzItYnl0ZXM=", time.Hour)
	require.NoError(t, err)
	cfg := Config{
		JWTSecret:      "test-secret",
		OAuthProviders: oauth.Providers{"example": {AuthURL: "https://id.example/authorize"}},
		OAuthCookieTTL: time.Minute,
	}
	log := testutil.DiscardLog()
	e := newServer(cfg, log, pool, tokens.PublicKey(), newHandlers(cfg, log, pool, tokens))

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := testutil.Do(t, e, tt.method, tt.target, nil)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}
