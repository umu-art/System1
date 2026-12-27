package auth_test

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/access"
	"system1/platform/internal/access/sqlc"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
)

type fakeUsers struct {
	sqlc.Querier
	role    string
	err     error
	userIDs []uuid.UUID
}

func (f *fakeUsers) GetUserRole(_ context.Context, id uuid.UUID) (string, error) {
	f.userIDs = append(f.userIDs, id)
	return f.role, f.err
}

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	require.NoError(t, err)
	return token
}

func TestRequireActiveUser(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	_, otherPrivate, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)

	userID := uuid.New()
	claims := func(sub string, ttl time.Duration) jwt.MapClaims {
		return jwt.MapClaims{"sub": sub, "role": "classic", "exp": time.Now().Add(ttl).Unix()}
	}
	valid := claims(userID.String(), time.Hour)
	token := sign(t, jwt.SigningMethodEdDSA, private, valid)

	tests := []struct {
		name    string
		token   string
		q       *fakeUsers
		want    int
		lookups []uuid.UUID
		users   []access.User
	}{
		{"role from database", token, &fakeUsers{role: "admin"}, http.StatusOK, []uuid.UUID{userID}, []access.User{access.NewUser(userID, "admin")}},
		{"removed user", token, &fakeUsers{err: pgx.ErrNoRows}, http.StatusUnauthorized, []uuid.UUID{userID}, nil},
		{"no cookie", "", &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
		{"expired", sign(t, jwt.SigningMethodEdDSA, private, claims(userID.String(), -time.Minute)), &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
		{"other key", sign(t, jwt.SigningMethodEdDSA, otherPrivate, valid), &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
		{"HS256 signed with public key", sign(t, jwt.SigningMethodHS256, []byte(public), valid), &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
		{"no expiration", sign(t, jwt.SigningMethodEdDSA, private, jwt.MapClaims{"sub": userID.String()}), &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
		{"subject is not UUID", sign(t, jwt.SigningMethodEdDSA, private, claims("not-a-uuid", time.Hour)), &fakeUsers{role: "admin"}, http.StatusUnauthorized, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []access.User
			e := httpx.New(testutil.DiscardLog())
			e.GET("/", func(c echo.Context) error {
				got = append(got, auth.CurrentUser(c))
				return c.NoContent(http.StatusOK)
			}, auth.RequireActiveUser(public, access.NewUsers(tt.q)))
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			if tt.token != "" {
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tt.token})
			}
			rec := httptest.NewRecorder()

			e.ServeHTTP(rec, req)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
			require.Equal(t, tt.lookups, tt.q.userIDs)
			require.Equal(t, tt.users, got)
		})
	}
}
