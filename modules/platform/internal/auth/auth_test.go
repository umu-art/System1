package auth_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
)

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
