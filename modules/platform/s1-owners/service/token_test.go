package service_test

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/s1-owners/service"
)

const testSecret = "test-secret"

func TestTokensIssueParse(t *testing.T) {
	tokens := service.NewTokens(testSecret, time.Hour)
	id := uuid.New()
	token, err := tokens.Issue(id, "classic")
	require.NoError(t, err)

	got, err := tokens.Parse(token)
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

func TestTokensExpired(t *testing.T) {
	tokens := service.NewTokens(testSecret, -time.Minute)
	token, err := tokens.Issue(uuid.New(), "classic")
	require.NoError(t, err)

	_, err = tokens.Parse(token)
	require.ErrorIs(t, err, jwt.ErrTokenExpired)
}

func TestTokensWrongSecret(t *testing.T) {
	token, err := service.NewTokens("other-secret", time.Hour).Issue(uuid.New(), "classic")
	require.NoError(t, err)

	_, err = service.NewTokens(testSecret, time.Hour).Parse(token)
	require.ErrorIs(t, err, jwt.ErrTokenSignatureInvalid)
}

func TestTokensRejectsOtherAlgorithm(t *testing.T) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{
		"sub": uuid.NewString(),
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(testSecret))
	require.NoError(t, err)

	_, err = service.NewTokens(testSecret, time.Hour).Parse(token)
	require.Error(t, err)
}

func TestTokensRequiresExpiration(t *testing.T) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": uuid.NewString(),
	}).SignedString([]byte(testSecret))
	require.NoError(t, err)

	_, err = service.NewTokens(testSecret, time.Hour).Parse(token)
	require.Error(t, err)
}

func TestTokensRejectsBadSubject(t *testing.T) {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "not-a-uuid",
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(testSecret))
	require.NoError(t, err)

	_, err = service.NewTokens(testSecret, time.Hour).Parse(token)
	require.Error(t, err)
}
