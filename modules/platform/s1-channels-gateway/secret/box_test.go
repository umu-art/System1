package secret

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
)

func newKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(key)
}

func TestBoxRoundTrip(t *testing.T) {
	box, err := New(newKey(t))
	require.NoError(t, err)

	data, err := box.Encrypt("123456789:token")
	require.NoError(t, err)
	require.NotContains(t, string(data), "123456789:token")

	plain, err := box.Decrypt(data)
	require.NoError(t, err)
	require.Equal(t, "123456789:token", plain)
}

func TestBoxEncryptRandomNonce(t *testing.T) {
	box, err := New(newKey(t))
	require.NoError(t, err)

	a, err := box.Encrypt("token")
	require.NoError(t, err)
	b, err := box.Encrypt("token")
	require.NoError(t, err)

	require.NotEqual(t, a, b)
}

func TestBoxDecryptWrongKey(t *testing.T) {
	box, err := New(newKey(t))
	require.NoError(t, err)
	other, err := New(newKey(t))
	require.NoError(t, err)
	data, err := box.Encrypt("token")
	require.NoError(t, err)

	_, err = other.Decrypt(data)

	require.Error(t, err)
}

func TestBoxDecryptShortData(t *testing.T) {
	box, err := New(newKey(t))
	require.NoError(t, err)

	_, err = box.Decrypt([]byte{1, 2, 3})

	require.Error(t, err)
}

func TestNewInvalidKey(t *testing.T) {
	for _, key := range []string{"", "not base64!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		t.Run(key, func(t *testing.T) {
			_, err := New(key)

			require.Error(t, err)
		})
	}
}
