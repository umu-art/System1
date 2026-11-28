//go:build integration

package main

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
)

// newDialog создаёт сервис, клиента и личный диалог, возвращает id клиента и диалога.
func newDialog(t *testing.T, env *testEnv) (clientID uuid.UUID, dialog dialogsapi.DialogDto) {
	t.Helper()
	clientID = insertClient(t, env.pool)
	return clientID, createDialog(t, env, clientID, testutil.CreateService(t, env.pool))
}

func postMessage(t *testing.T, env *testEnv, body map[string]any) dialogsapi.MessageDto {
	t.Helper()
	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return testutil.DecodeJSON[dialogsapi.MessageDto](t, rec)
}

func TestCreateMessageInbound(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	sentAt := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

	got := postMessage(t, env, map[string]any{
		"dialogId":   dialog.Id,
		"clientId":   clientID,
		"direction":  "inbound",
		"text":       "Здравствуйте!",
		"externalId": "4521",
		"sentAt":     sentAt,
	})

	require.Equal(t, dialog.Id, got.DialogId)
	require.Equal(t, clientID.String(), got.ClientId)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_INBOUND, got.Direction)
	require.Equal(t, "Здравствуйте!", got.Text)
	require.Equal(t, "4521", got.ExternalId)
	require.True(t, sentAt.Equal(got.SentAt))
	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING, got.ProcessingStatus)
	require.Empty(t, got.DeliveryStatus)
	require.Equal(t, []published{{queue: "s1.dialogs.inbound", body: `{"messageId":"` + got.Id + `"}`}},
		env.publisher.published())

	var lastMessageAt *time.Time
	err := env.pool.QueryRow(t.Context(), `select last_message_at from dialogs.dialogs where id = $1`,
		uuid.MustParse(dialog.Id)).Scan(&lastMessageAt)
	require.NoError(t, err)
	require.NotNil(t, lastMessageAt)
}

func TestCreateMessageOutbound(t *testing.T) {
	env := setup(t)
	_, dialog := newDialog(t, env)

	got := postMessage(t, env, map[string]any{
		"dialogId":  dialog.Id,
		"direction": "outbound",
		"text":      "Доставка бесплатная",
	})

	require.Empty(t, got.ClientId)
	require.Equal(t, dialogsapi.MESSAGEDIRECTION_OUTBOUND, got.Direction)
	require.Equal(t, dialogsapi.MESSAGEDELIVERYSTATUS_PENDING, got.DeliveryStatus)
	require.Empty(t, got.ProcessingStatus)
	require.Equal(t, []published{{
		queue: "s1.dialogs.outbound",
		body:  `{"messageId":"` + got.Id + `","dialogId":"` + dialog.Id + `","text":"Доставка бесплатная"}`,
	}}, env.publisher.published())
}

func TestCreateMessageDuplicateExternalID(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	body := map[string]any{
		"dialogId":   dialog.Id,
		"clientId":   clientID,
		"direction":  "inbound",
		"text":       "Здравствуйте!",
		"externalId": "4521",
	}

	first := postMessage(t, env, body)
	second := postMessage(t, env, body)

	require.Equal(t, first.Id, second.Id)
	require.Len(t, env.publisher.published(), 1)
	var count int
	err := env.pool.QueryRow(t.Context(), `select count(*) from dialogs.messages where dialog_id = $1`,
		uuid.MustParse(dialog.Id)).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestCreateMessageNotForEngine(t *testing.T) {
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
			_, err := env.pool.Exec(t.Context(), tt.query, clientID)
			require.NoError(t, err)

			got := postMessage(t, env, map[string]any{
				"dialogId":  dialog.Id,
				"clientId":  clientID,
				"direction": "inbound",
				"text":      "Здравствуйте!",
			})

			require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSED, got.ProcessingStatus)
			require.Empty(t, env.publisher.published())
		})
	}
}

func TestCreateMessagePublishFailed(t *testing.T) {
	env := setup(t)
	env.publisher.err = errors.New("rabbitmq unavailable")
	clientID, dialog := newDialog(t, env)

	got := postMessage(t, env, map[string]any{
		"dialogId":  dialog.Id,
		"clientId":  clientID,
		"direction": "inbound",
		"text":      "Здравствуйте!",
	})

	require.Equal(t, dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING, got.ProcessingStatus)
}

func TestCreateMessageNotFound(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)
	_, other := newDialog(t, env)
	_, removed := newDialog(t, env)
	_, err := env.pool.Exec(t.Context(), `update dialogs.dialogs set removed = true where id = $1`,
		uuid.MustParse(removed.Id))
	require.NoError(t, err)

	tests := []struct {
		name string
		body map[string]any
	}{
		{"нет диалога", map[string]any{"dialogId": uuid.New(), "direction": "outbound", "text": "Ответ"}},
		{"диалог удалён", map[string]any{"dialogId": removed.Id, "direction": "outbound", "text": "Ответ"}},
		{"клиент не участник", map[string]any{
			"dialogId": dialog.Id, "clientId": insertClient(t, env.pool), "direction": "inbound", "text": "Привет",
		}},
		{"клиент из другого диалога", map[string]any{
			"dialogId": other.Id, "clientId": clientID, "direction": "inbound", "text": "Привет",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message", tt.body)

			require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
		})
	}
	require.Empty(t, env.publisher.published())
}

func TestCreateMessageInvalid(t *testing.T) {
	env := setup(t)
	clientID, dialog := newDialog(t, env)

	tests := []struct {
		name string
		body map[string]any
	}{
		{"inbound без clientId", map[string]any{"dialogId": dialog.Id, "direction": "inbound", "text": "Привет"}},
		{"outbound с clientId", map[string]any{
			"dialogId": dialog.Id, "clientId": clientID, "direction": "outbound", "text": "Ответ",
		}},
		{"outbound с externalId", map[string]any{
			"dialogId": dialog.Id, "direction": "outbound", "text": "Ответ", "externalId": "1",
		}},
		{"пустой text", map[string]any{"dialogId": dialog.Id, "clientId": clientID, "direction": "inbound", "text": " "}},
		{"неизвестный direction", map[string]any{"dialogId": dialog.Id, "direction": "sideways", "text": "Привет"}},
		{"dialogId не uuid", map[string]any{"dialogId": "abc", "direction": "outbound", "text": "Ответ"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/message", tt.body)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
	require.Empty(t, env.publisher.published())
}
