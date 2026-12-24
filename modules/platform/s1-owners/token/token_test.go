package token_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
	"system1/platform/s1-owners/token"
)

func encodedKey(size int) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", size)))
}

func TestIssue(t *testing.T) {
	issuer, err := token.NewIssuer(encodedKey(32), time.Hour)
	require.NoError(t, err)
	id := uuid.New()
	signed, err := issuer.Issue(id, "classic")
	require.NoError(t, err)

	got, err := auth.Parse(issuer.PublicKey(), signed)
	require.NoError(t, err)
	require.Equal(t, id, got)

	claims := jwt.MapClaims{}
	_, _, err = jwt.NewParser().ParseUnverified(signed, claims)
	require.NoError(t, err)
	require.Equal(t, id.String(), claims["sub"])
	require.Equal(t, "classic", claims["role"])
	require.Contains(t, claims, "iat")
	require.Contains(t, claims, "exp")
}

func TestNewIssuerInvalidKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{"empty", ""},
		{"not base64", "not base64!"},
		{"short", encodedKey(31)},
		{"long", encodedKey(64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := token.NewIssuer(tt.key, time.Hour)

			require.Error(t, err)
			if tt.key != "" {
				require.NotContains(t, err.Error(), tt.key)
			}
		})
	}
}
