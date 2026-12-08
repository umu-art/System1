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
	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindUnavailable, ae.Kind)

	release()
	release, err = l.Acquire(t.Context())
	require.NoError(t, err)
	release()
}
