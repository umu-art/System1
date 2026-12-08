package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
)

func TestLimiterQueueTimeout(t *testing.T) {
	l := NewLimiter(1, 10*time.Millisecond)
	release, err := l.Acquire(t.Context())
	require.NoError(t, err)

	_, err = l.Acquire(t.Context())
	require.Error(t, err)
	_, ok := apperr.As(err)
	require.False(t, ok)

	release()
	release, err = l.Acquire(t.Context())
	require.NoError(t, err)
	release()
}
