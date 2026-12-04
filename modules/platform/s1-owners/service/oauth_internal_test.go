package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodeChallengeS256(t *testing.T) {
	// Значение посчитано независимо: base64url(sha256(verifier)) без паддинга.
	require.Equal(t, "qDlxromq6skWEoe2fu_SdeKS3G4xO047erZkNtm5OnU",
		codeChallenge("dBjftJeZ4CVP-mJ92K9ZnJxXrWjGYk3dKe8dHgg1RXY"))
}

func TestRandomStringLength(t *testing.T) {
	a, err := randomString()
	require.NoError(t, err)
	b, err := randomString()
	require.NoError(t, err)
	require.Len(t, a, 43)
	require.NotEqual(t, a, b)
	require.NotContains(t, a, "=")
}

func TestValueAt(t *testing.T) {
	data := map[string]any{
		"default_email": "ivan@example.com",
		"user": map[string]any{
			"email":   "vk@example.com",
			"user_id": float64(42),
			"profile": map[string]any{"first_name": "Иван"},
		},
	}
	tests := []struct {
		path string
		want string
	}{
		{"default_email", "ivan@example.com"},
		{"user.email", "vk@example.com"},
		{"user.profile.first_name", "Иван"},
		{"user.user_id", ""},
		{"user", ""},
		{"user.missing", ""},
		{"default_email.x", ""},
		{"missing.email", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			require.Equal(t, tt.want, valueAt(data, tt.path))
		})
	}
}

func TestProviderName(t *testing.T) {
	require.Equal(t, "Иван", providerName("  Иван "))
	require.Empty(t, providerName("   "))
	long := providerName(strings.Repeat("я", maxNameLen+10))
	require.Equal(t, maxNameLen, len([]rune(long)))
}
