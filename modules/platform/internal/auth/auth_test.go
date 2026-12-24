package auth_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
)

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	require.NoError(t, err)
	return token
}

func TestRequireUser(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	_, otherPrivate, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	userID := uuid.New()
	claims := func(sub string, ttl time.Duration) jwt.MapClaims {
		return jwt.MapClaims{"sub": sub, "exp": time.Now().Add(ttl).Unix()}
	}
	valid := claims(userID.String(), time.Hour)

	tests := []struct {
		name  string
		token string
		want  int
	}{
		{"valid", sign(t, jwt.SigningMethodEdDSA, private, valid), http.StatusOK},
		{"no cookie", "", http.StatusUnauthorized},
		{"expired", sign(t, jwt.SigningMethodEdDSA, private, claims(userID.String(), -time.Minute)), http.StatusUnauthorized},
		{"other key", sign(t, jwt.SigningMethodEdDSA, otherPrivate, valid), http.StatusUnauthorized},
		{"HS256 signed with public key", sign(t, jwt.SigningMethodHS256, []byte(public), valid), http.StatusUnauthorized},
		{"no expiration", sign(t, jwt.SigningMethodEdDSA, private, jwt.MapClaims{"sub": userID.String()}), http.StatusUnauthorized},
		{"subject is not UUID", sign(t, jwt.SigningMethodEdDSA, private, claims("not-a-uuid", time.Hour)), http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []uuid.UUID
			e := httpx.New(testutil.DiscardLog())
			e.GET("/", func(c echo.Context) error {
				got = append(got, auth.UserID(c))
				return c.NoContent(http.StatusOK)
			}, auth.RequireUser(public))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			if tt.token != "" {
				req.AddCookie(&http.Cookie{Name: "s1_token", Value: tt.token})
			}
			rec := httptest.NewRecorder()

			e.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code)
			if tt.want == http.StatusOK {
				require.Equal(t, []uuid.UUID{userID}, got)
			} else {
				require.Empty(t, got)
			}
		})
	}
}

func TestParsePublicKey(t *testing.T) {
	public, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	got, err := auth.ParsePublicKey(base64.StdEncoding.EncodeToString(public))

	require.NoError(t, err)
	require.Equal(t, public, got)
	for _, value := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(public[:31])} {
		_, err := auth.ParsePublicKey(value)
		require.Error(t, err, value)
	}
}
