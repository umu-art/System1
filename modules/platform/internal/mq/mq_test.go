package mq

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublishNotConnected(t *testing.T) {
	c := New("amqp://localhost:1/", slog.New(slog.DiscardHandler), QueueInbound)

	err := c.Publish(t.Context(), QueueInbound, "m1", []byte(`{}`))

	require.ErrorIs(t, err, ErrNotConnected)
}

func TestConsumeNotConnected(t *testing.T) {
	c := New("amqp://localhost:1/", slog.New(slog.DiscardHandler), QueueOutbound)

	err := c.Consume(t.Context(), QueueOutbound, 1, func(Delivery) {})

	require.ErrorIs(t, err, ErrNotConnected)
}
