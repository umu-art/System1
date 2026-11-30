package logx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHandlerAddsContextAttrs(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewHandler(slog.NewJSONHandler(&buf, nil))).With(slog.String("preset", "logger"))
	ctx := With(t.Context(), slog.String("dialog.id", "old"), slog.String("preset", "ctx"))
	ctx = With(ctx, slog.String("dialog.id", "new"), slog.String("record", "ctx"))

	log.InfoContext(ctx, "event", slog.String("record", "call"))

	line := buf.String()
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(line), &got))
	require.Equal(t, "logger", got["preset"])
	require.Equal(t, "call", got["record"])
	require.Equal(t, "new", got["dialog.id"])
	for _, key := range []string{`"preset"`, `"record"`, `"dialog.id"`} {
		require.Equal(t, 1, strings.Count(line, key), key)
	}
}

func TestHandlerKeepsContextOrder(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewHandler(slog.NewJSONHandler(&buf, nil)))
	ctx := With(t.Context(), slog.String("channel.id", "c"))
	ctx = With(ctx, slog.String("client.id", "u"))
	ctx = With(ctx, slog.String("dialog.id", "d"))

	log.InfoContext(ctx, "event")

	line := buf.String()
	channel := strings.Index(line, `"channel.id"`)
	client := strings.Index(line, `"client.id"`)
	dialog := strings.Index(line, `"dialog.id"`)
	require.Less(t, channel, client)
	require.Less(t, client, dialog)
}

func TestHandlerWithoutContextAttrs(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(NewHandler(slog.NewJSONHandler(&buf, nil)))

	log.InfoContext(t.Context(), "event")

	var got map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	require.Equal(t, "event", got["msg"])
}
