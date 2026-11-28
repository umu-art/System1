//go:build integration

package main

import (
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
)

func insertClient(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := pool.Exec(t.Context(), `insert into dialogs.clients (id, display_name) values ($1, 'Клиент')`, id)
	require.NoError(t, err)
	return id
}

func createDialog(t *testing.T, env *testEnv, clientID, serviceID uuid.UUID) dialogsapi.DialogDto {
	t.Helper()
	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/dialog", map[string]any{
		"clientId":  clientID,
		"serviceId": serviceID,
		"type":      "private",
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return testutil.DecodeJSON[dialogsapi.DialogDto](t, rec)
}

func TestCreateDialog(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := insertClient(t, env.pool)

	got := createDialog(t, env, clientID, serviceID)

	require.Equal(t, serviceID.String(), got.ServiceId)
	require.Equal(t, []string{clientID.String()}, got.ClientIds)
	require.Equal(t, dialogsapi.DIALOGTYPE_PRIVATE, got.Type)
	require.Equal(t, dialogsapi.DIALOGSTATUS_ACTIVE, got.Status)
	require.False(t, got.Created.IsZero())

	var blocked, restricted bool
	err := env.pool.QueryRow(t.Context(),
		`select blocked, restricted from dialogs.service_clients where service_id = $1 and client_id = $2`,
		serviceID, clientID).Scan(&blocked, &restricted)
	require.NoError(t, err)
	require.False(t, blocked)
	require.False(t, restricted)
}

func TestCreateDialogReturnsExisting(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := insertClient(t, env.pool)

	first := createDialog(t, env, clientID, serviceID)
	second := createDialog(t, env, clientID, serviceID)

	require.Equal(t, first.Id, second.Id)
	var dialogs, serviceClients int
	err := env.pool.QueryRow(t.Context(),
		`select (select count(*) from dialogs.dialogs where service_id = $1),
		        (select count(*) from dialogs.service_clients where service_id = $1)`, serviceID).
		Scan(&dialogs, &serviceClients)
	require.NoError(t, err)
	require.Equal(t, 1, dialogs)
	require.Equal(t, 1, serviceClients)
}

func TestCreateDialogAfterRemoved(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := insertClient(t, env.pool)
	first := createDialog(t, env, clientID, serviceID)
	_, err := env.pool.Exec(t.Context(), `update dialogs.dialogs set removed = true where id = $1`, uuid.MustParse(first.Id))
	require.NoError(t, err)

	second := createDialog(t, env, clientID, serviceID)

	require.NotEqual(t, first.Id, second.Id)
	require.Equal(t, []string{clientID.String()}, second.ClientIds)
}

func TestCreateDialogOtherService(t *testing.T) {
	env := setup(t)
	clientID := insertClient(t, env.pool)

	first := createDialog(t, env, clientID, testutil.CreateService(t, env.pool))
	second := createDialog(t, env, clientID, testutil.CreateService(t, env.pool))

	require.NotEqual(t, first.Id, second.Id)
}

func TestCreateDialogErrors(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := insertClient(t, env.pool)

	tests := []struct {
		name   string
		body   map[string]any
		status int
	}{
		{"group", map[string]any{"clientId": clientID, "serviceId": serviceID, "type": "group"}, http.StatusNotImplemented},
		{"нет клиента", map[string]any{"clientId": uuid.New(), "serviceId": serviceID, "type": "private"}, http.StatusNotFound},
		{"нет сервиса", map[string]any{"clientId": clientID, "serviceId": uuid.New(), "type": "private"}, http.StatusNotFound},
		{"нет clientId", map[string]any{"serviceId": serviceID, "type": "private"}, http.StatusBadRequest},
		{"serviceId не uuid", map[string]any{"clientId": clientID, "serviceId": "abc", "type": "private"}, http.StatusBadRequest},
		{"неизвестный type", map[string]any{"clientId": clientID, "serviceId": serviceID, "type": "channel"}, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/dialog", tt.body)

			require.Equal(t, tt.status, rec.Code, rec.Body.String())
		})
	}
}

func TestCreateDialogOwnersError(t *testing.T) {
	env := setup(t)
	env.owners.err = errors.New("owners unavailable")

	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/dialog", map[string]any{
		"clientId":  insertClient(t, env.pool),
		"serviceId": testutil.CreateService(t, env.pool),
		"type":      "private",
	})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestCreateDialogConcurrent(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := insertClient(t, env.pool)

	const n = 5
	ids := make(chan string, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/dialog", map[string]any{
				"clientId":  clientID,
				"serviceId": serviceID,
				"type":      "private",
			})
			if rec.Code == http.StatusCreated {
				ids <- testutil.DecodeJSON[dialogsapi.DialogDto](t, rec).Id
			}
		})
	}
	wg.Wait()
	close(ids)

	var got []string
	for id := range ids {
		got = append(got, id)
	}
	require.Len(t, got, n)
	for _, id := range got {
		require.Equal(t, got[0], id)
	}
}
