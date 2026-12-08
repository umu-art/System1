package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
)

func TestLimiterQueueTimeout(t *testing.T) {
	l := NewLimiter(1, 10*time.Millisecond, time.Minute)
	_, release, err := l.Acquire(t.Context())
	require.NoError(t, err)

	_, _, err = l.Acquire(t.Context())
	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindUnavailable, ae.Kind)

	release()
	_, release, err = l.Acquire(t.Context())
	require.NoError(t, err)
	release()
}

func TestLimiterStreamTimeoutStartsAfterSlot(t *testing.T) {
	l := NewLimiter(1, time.Second, time.Minute)
	ctx, release, err := l.Acquire(t.Context())
	require.NoError(t, err)

	deadline, ok := ctx.Deadline()
	require.True(t, ok)
	require.WithinDuration(t, time.Now().Add(time.Minute), deadline, time.Second)

	release()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}
