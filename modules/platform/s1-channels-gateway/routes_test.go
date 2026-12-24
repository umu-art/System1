package main

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
)

func TestRoutesAuth(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	token, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"sub": uuid.NewString(),
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(private)
	require.NoError(t, err)

	const channel = "/api/channels-gateway/channel"
	tests := []struct {
		method string
		target string
		token  string
		want   int
	}{
		{http.MethodPost, channel, "", http.StatusUnauthorized},
		{http.MethodGet, channel, "", http.StatusUnauthorized},
		{http.MethodPut, channel, "", http.StatusUnauthorized},
		{http.MethodDelete, channel, "", http.StatusUnauthorized},
		{http.MethodGet, channel + "/list", "", http.StatusUnauthorized},
		{http.MethodGet, channel + "?id=x", token, http.StatusBadRequest},

		{http.MethodPost, "/api/channels-gateway/webhook", "", http.StatusBadRequest},
		{http.MethodGet, "/healthz", "", http.StatusOK},
	}
	pool, err := pgxpool.New(t.Context(), "postgres://localhost/unused")
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	e := newServer(Config{}, testutil.DiscardLog(), pool, public, nil, nil)

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.target, nil)
			if tt.token != "" {
				req.AddCookie(&http.Cookie{Name: "s1_token", Value: tt.token})
			}
			rec := httptest.NewRecorder()

			e.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}
