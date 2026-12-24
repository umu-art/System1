package service_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
	"system1/platform/s1-owners/service"
)

func encodedKey(size int) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", size)))
}

func TestTokensIssue(t *testing.T) {
	tokens, err := service.NewTokens(encodedKey(32), time.Hour)
	require.NoError(t, err)
	id := uuid.New()
	token, err := tokens.Issue(id, "classic")
	require.NoError(t, err)

	got, err := auth.Parse(tokens.PublicKey(), token)
	require.NoError(t, err)
	require.Equal(t, id, got)

	claims := jwt.MapClaims{}
	_, _, err = jwt.NewParser().ParseUnverified(token, claims)
	require.NoError(t, err)
	require.Equal(t, id.String(), claims["sub"])
	require.Equal(t, "classic", claims["role"])
	require.Contains(t, claims, "iat")
	require.Contains(t, claims, "exp")
}

func TestNewTokensInvalidKey(t *testing.T) {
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
			_, err := service.NewTokens(tt.key, time.Hour)

			require.Error(t, err)
			if tt.key != "" {
				require.NotContains(t, err.Error(), tt.key)
			}
		})
	}
}
