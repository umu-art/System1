package workflowhttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

func TestOwnerFromCookie(t *testing.T) {
	key := uuid.NewString()
	t.Setenv("JWT_SECRET", key)
	t.Setenv("AUTH_COOKIE_NAME", "owner_session")
	id := uuid.NewString()
	future := jwt.NewNumericDate(time.Now().Add(time.Hour))
	signed := func(subject string, expires *jwt.NumericDate, method jwt.SigningMethod, secret string) string {
		t.Helper()
		value, err := jwt.NewWithClaims(method, jwt.RegisteredClaims{Subject: subject, ExpiresAt: expires}).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	valid := signed(id, future, jwt.SigningMethodHS256, key)
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"owner", valid, 200},
		{"empty", "", 401},
		{"invalid", "invalid", 401},
		{"expired", signed(id, jwt.NewNumericDate(time.Now().Add(-time.Hour)), jwt.SigningMethodHS256, key), 401},
		{"missing expiry", signed(id, nil, jwt.SigningMethodHS256, key), 401},
		{"unexpected method", signed(id, future, jwt.SigningMethodHS512, key), 401},
		{"other issuer key", signed(id, future, jwt.SigningMethodHS256, uuid.NewString()), 401},
		{"empty subject", signed("", future, jwt.SigningMethodHS256, key), 401},
		{"zero uuid", signed(uuid.Nil.String(), future, jwt.SigningMethodHS256, key), 401},
		{"missing configuration", valid, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want == 503 {
				t.Setenv("JWT_SECRET", "")
			}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.AddCookie(&http.Cookie{Name: "owner_session", Value: tc.value})
			got, err := sessionOwner(r)
			if tc.want == 200 {
				if err != nil || got != id {
					t.Fatalf("unexpected owner %q, err=%v", got, err)
				}
				return
			}
			var status *echo.HTTPError
			if got != "" || !errors.As(err, &status) || status.Code != tc.want {
				t.Fatalf("expected HTTP %d and no owner, got %q, %v", tc.want, got, err)
			}
		})
	}
}
