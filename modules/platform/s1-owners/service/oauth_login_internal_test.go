package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTrimName(t *testing.T) {
	require.Equal(t, "Иван", trimName("  Иван "))
	require.Empty(t, trimName("   "))
	long := trimName(strings.Repeat("я", maxNameLen+10))
	require.Equal(t, maxNameLen, len([]rune(long)))
}
