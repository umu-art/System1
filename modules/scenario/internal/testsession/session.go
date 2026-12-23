package testsession

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func Configure(t testing.TB) {
	t.Helper()
	t.Setenv("JWT_SECRET", uuid.NewString())
	t.Setenv("AUTH_COOKIE_NAME", "s1_token")
}

func Cookie(t testing.TB, id string) *http.Cookie {
	t.Helper()
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Subject:   id,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(os.Getenv("JWT_SECRET")))
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: os.Getenv("AUTH_COOKIE_NAME"), Value: token}
}
