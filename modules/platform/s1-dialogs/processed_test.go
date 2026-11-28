//go:build integration

package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
)

func markProcessed(t *testing.T, env *testEnv, messageID string) int {
	t.Helper()
	return testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/processed", map[string]any{"messageId": messageID}).Code
}

func messageUpdated(t *testing.T, env *testEnv, messageID string) time.Time {
	t.Helper()
	var updated time.Time
	err := env.pool.QueryRow(t.Context(), `select updated from dialogs.messages where id = $1`,
		uuid.MustParse(messageID)).Scan(&updated)
	require.NoError(t, err)
	return updated
}

func TestMarkMessageProcessed(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	first := postInbound(t, env, clientID, dialog.Id)
	second := postInbound(t, env, clientID, dialog.Id)
	require.Equal(t, http.StatusOK, takeMessage(t, env, first.Id))

	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/processed", map[string]any{"messageId": first.Id})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, "processed", processingStatus(t, env, first.Id))
	require.Equal(t, http.StatusConflict, takeMessage(t, env, first.Id))
	require.Equal(t, http.StatusOK, takeMessage(t, env, second.Id))
}

func TestMarkMessageProcessedTwice(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	msg := postInbound(t, env, clientID, dialog.Id)
	require.Equal(t, http.StatusOK, takeMessage(t, env, msg.Id))
	require.Equal(t, http.StatusOK, markProcessed(t, env, msg.Id))
	updated := messageUpdated(t, env, msg.Id)

	require.Equal(t, http.StatusOK, markProcessed(t, env, msg.Id))
	require.Equal(t, "processed", processingStatus(t, env, msg.Id))
	require.True(t, updated.Equal(messageUpdated(t, env, msg.Id)))
}

func TestMarkMessageProcessedPending(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	msg := postInbound(t, env, clientID, dialog.Id)

	require.Equal(t, http.StatusOK, markProcessed(t, env, msg.Id))
	require.Equal(t, "processed", processingStatus(t, env, msg.Id))
}

func TestMarkMessageProcessedRemovedDialog(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	msg := postInbound(t, env, clientID, dialog.Id)
	require.Equal(t, http.StatusOK, takeMessage(t, env, msg.Id))
	_, err := env.pool.Exec(t.Context(), `update dialogs.dialogs set removed = true where id = $1`,
		uuid.MustParse(dialog.Id))
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, markProcessed(t, env, msg.Id))
	require.Equal(t, "processed", processingStatus(t, env, msg.Id))
}

func TestMarkMessageProcessedNotFound(t *testing.T) {
	env := setup(t)
	_, dialog := newDialog(t, env)
	reply := postMessage(t, env, map[string]any{"dialogId": dialog.Id, "direction": "outbound", "text": "Ответ"})

	tests := []struct {
		name string
		id   string
	}{
		{"нет сообщения", uuid.NewString()},
		{"ответ, а не сообщение клиента", reply.Id},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, markProcessed(t, env, tt.id))
		})
	}
}

func TestMarkMessageProcessedInvalid(t *testing.T) {
	env := setup(t)

	tests := []struct {
		name string
		body map[string]any
	}{
		{"нет messageId", map[string]any{}},
		{"messageId не uuid", map[string]any{"messageId": "abc"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/processed", tt.body)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}
