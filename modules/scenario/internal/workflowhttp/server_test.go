package workflowhttp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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
	publicKey, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, otherKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_PUBLIC_KEY", base64.StdEncoding.EncodeToString(publicKey))
	t.Setenv("AUTH_COOKIE_NAME", "owner_session")
	id := uuid.NewString()
	future := jwt.NewNumericDate(time.Now().Add(time.Hour))
	signed := func(subject string, expires *jwt.NumericDate, method jwt.SigningMethod, signingKey any) string {
		t.Helper()
		value, err := jwt.NewWithClaims(method, jwt.RegisteredClaims{Subject: subject, ExpiresAt: expires}).SignedString(signingKey)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	valid := signed(id, future, jwt.SigningMethodEdDSA, key)
	legacyKey := uuid.NewString()
	t.Setenv("JWT_SECRET", legacyKey)
	for _, tc := range []struct {
		name, value string
		want        int
	}{
		{"owner", valid, 200},
		{"empty", "", 401},
		{"invalid", "invalid", 401},
		{"expired", signed(id, jwt.NewNumericDate(time.Now().Add(-time.Hour)), jwt.SigningMethodEdDSA, key), 401},
		{"missing expiry", signed(id, nil, jwt.SigningMethodEdDSA, key), 401},
		{"legacy session", signed(id, future, jwt.SigningMethodHS256, []byte(legacyKey)), 401},
		{"other issuer key", signed(id, future, jwt.SigningMethodEdDSA, otherKey), 401},
		{"empty subject", signed("", future, jwt.SigningMethodEdDSA, key), 401},
		{"zero uuid", signed(uuid.Nil.String(), future, jwt.SigningMethodEdDSA, key), 401},
		{"invalid subject", signed("invalid", future, jwt.SigningMethodEdDSA, key), 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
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

func TestInvalidOwnerPublicKey(t *testing.T) {
	t.Setenv("AUTH_COOKIE_NAME", "s1_token")
	for name, key := range map[string]string{
		"missing":        "",
		"invalid base64": "!",
		"wrong size":     base64.StdEncoding.EncodeToString([]byte("short")),
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("JWT_PUBLIC_KEY", key)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.AddCookie(&http.Cookie{Name: "s1_token", Value: "invalid"})
			got, err := sessionOwner(r)
			var status *echo.HTTPError
			if got != "" || !errors.As(err, &status) || status.Code != http.StatusServiceUnavailable {
				t.Fatalf("expected HTTP 503 and no owner, got %q, %v", got, err)
			}
		})
	}
}
