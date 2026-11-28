package mq

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublishNotConnected(t *testing.T) {
	c := New("amqp://localhost:1/", slog.New(slog.DiscardHandler), QueueInbound)

	err := c.Publish(t.Context(), QueueInbound, []byte(`{}`))

	require.ErrorIs(t, err, ErrNotConnected)
}
