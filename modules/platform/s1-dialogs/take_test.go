//go:build integration

package main

import (
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
)

func postInbound(t *testing.T, env *testEnv, clientID uuid.UUID, dialogID string) dialogsapi.MessageDto {
	t.Helper()
	return postMessage(t, env, map[string]any{
		"dialogId":  dialogID,
		"clientId":  clientID,
		"direction": "inbound",
		"text":      "Здравствуйте!",
	})
}

func takeMessage(t *testing.T, env *testEnv, messageID string) int {
	t.Helper()
	return testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/take", map[string]any{"messageId": messageID}).Code
}

func processingStatus(t *testing.T, env *testEnv, messageID string) string {
	t.Helper()
	var status string
	err := env.pool.QueryRow(t.Context(), `select processing_status from dialogs.messages where id = $1`,
		uuid.MustParse(messageID)).Scan(&status)
	require.NoError(t, err)
	return status
}

func setProcessed(t *testing.T, env *testEnv, messageID string) {
	t.Helper()
	_, err := env.pool.Exec(t.Context(), `update dialogs.messages set processing_status = 'processed' where id = $1`,
		uuid.MustParse(messageID))
	require.NoError(t, err)
}

func TestTakeMessage(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	msg := postInbound(t, env, clientID, dialog.Id)

	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/take", map[string]any{"messageId": msg.Id})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[dialogsapi.MessageDto](t, rec)
	require.Equal(t, msg.Id, got.Id)
	require.Equal(t, dialog.Id, got.DialogId)
	require.Equal(t, clientID.String(), got.ClientId)
	require.Equal(t, "Здравствуйте!", got.Text)
	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSING, got.ProcessingStatus)

	var (
		taken     bool
		takeCount int
	)
	err := env.pool.QueryRow(t.Context(), `select taken_at is not null, take_count from dialogs.messages where id = $1`,
		uuid.MustParse(msg.Id)).Scan(&taken, &takeCount)
	require.NoError(t, err)
	require.True(t, taken)
	require.Equal(t, 1, takeCount)
}

func TestTakeMessageAlreadyTaken(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	taken := postInbound(t, env, clientID, dialog.Id)
	require.Equal(t, http.StatusOK, takeMessage(t, env, taken.Id))
	processed := postInbound(t, env, clientID, dialog.Id)
	setProcessed(t, env, processed.Id)

	require.Equal(t, http.StatusConflict, takeMessage(t, env, taken.Id))
	require.Equal(t, http.StatusConflict, takeMessage(t, env, processed.Id))
}

func TestTakeMessageNotFound(t *testing.T) {
	env := setup(t)
	_, dialog := newDialog(t, env)
	reply := postMessage(t, env, map[string]any{"dialogId": dialog.Id, "direction": "outbound", "text": "Ответ"})
	removedClientID, removed := newDialog(t, env)
	inRemoved := postInbound(t, env, removedClientID, removed.Id)
	_, err := env.pool.Exec(t.Context(), `update dialogs.dialogs set removed = true where id = $1`,
		uuid.MustParse(removed.Id))
	require.NoError(t, err)

	tests := []struct {
		name string
		id   string
	}{
		{"нет сообщения", uuid.NewString()},
		{"ответ, а не сообщение клиента", reply.Id},
		{"диалог удалён", inRemoved.Id},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, http.StatusNotFound, takeMessage(t, env, tt.id))
		})
	}
}

func TestTakeMessageClientNotServed(t *testing.T) {
	tests := []struct {
		name  string
		query string
	}{
		{"клиент заблокирован владельцем", `update dialogs.service_clients set blocked = true where client_id = $1`},
		{"тариф не позволяет", `update dialogs.service_clients set restricted = true where client_id = $1`},
		{"клиент заблокировал бота", `update dialogs.dialogs set status = 'client_blocked_bot'
			where id in (select dialog_id from dialogs.dialog_clients where client_id = $1)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := setup(t)
			clientID, dialog := newDialog(t, env)
			msg := postInbound(t, env, clientID, dialog.Id)
			_, err := env.pool.Exec(t.Context(), tt.query, clientID)
			require.NoError(t, err)

			require.Equal(t, http.StatusConflict, takeMessage(t, env, msg.Id))
			require.Equal(t, "processed", processingStatus(t, env, msg.Id))
		})
	}
}

func TestTakeMessageInOrder(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	first := postInbound(t, env, clientID, dialog.Id)
	second := postInbound(t, env, clientID, dialog.Id)
	otherDialog := createDialog(t, env, clientID, testutil.CreateService(t, env.pool))
	inOtherDialog := postInbound(t, env, clientID, otherDialog.Id)

	require.Equal(t, http.StatusLocked, takeMessage(t, env, second.Id))
	require.Equal(t, "pending", processingStatus(t, env, second.Id))
	require.Equal(t, http.StatusOK, takeMessage(t, env, inOtherDialog.Id))
	require.Equal(t, http.StatusOK, takeMessage(t, env, first.Id))
	require.Equal(t, http.StatusLocked, takeMessage(t, env, second.Id))
	setProcessed(t, env, first.Id)
	require.Equal(t, http.StatusOK, takeMessage(t, env, second.Id))
}

func TestTakeMessageSameCreated(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	a := postInbound(t, env, clientID, dialog.Id)
	b := postInbound(t, env, clientID, dialog.Id)
	_, err := env.pool.Exec(t.Context(), `update dialogs.messages set created = '2026-11-28T10:00:00Z' where id in ($1, $2)`,
		uuid.MustParse(a.Id), uuid.MustParse(b.Id))
	require.NoError(t, err)
	earlier, later := a.Id, b.Id
	if later < earlier {
		earlier, later = later, earlier
	}

	require.Equal(t, http.StatusLocked, takeMessage(t, env, later))
	require.Equal(t, http.StatusOK, takeMessage(t, env, earlier))
}

func TestTakeMessageConcurrent(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	msg := postInbound(t, env, clientID, dialog.Id)

	const n = 10
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			codes <- takeMessage(t, env, msg.Id)
		})
	}
	wg.Wait()
	close(codes)

	count := map[int]int{}
	for code := range codes {
		count[code]++
	}
	require.Equal(t, map[int]int{http.StatusOK: 1, http.StatusConflict: n - 1}, count)
}

func TestTakeMessageInvalid(t *testing.T) {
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
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message/take", tt.body)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}
