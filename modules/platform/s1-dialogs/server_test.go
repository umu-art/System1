//go:build integration

package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
)

type testEnv struct {
	e      *echo.Echo
	pool   *pgxpool.Pool
	owners *fakeOwners
}

func setup(t *testing.T) *testEnv {
	t.Helper()
	pool := testutil.Pool(t)
	owners := &fakeOwners{pool: pool}
	e := newServer(Config{Env: "test"}, slog.New(slog.DiscardHandler), pool, owners)
	return &testEnv{e: e, pool: pool, owners: owners}
}

// fakeOwners отвечает как сервис владельцев, читая owners.services из тестовой базы.
type fakeOwners struct {
	pool *pgxpool.Pool
	err  error
}

func (f *fakeOwners) GetService(ctx context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	if f.err != nil {
		return ownersapi.ServiceDto{}, f.err
	}
	var dto ownersapi.ServiceDto
	err := f.pool.QueryRow(ctx,
		`select id::text, owner_id::text, name, created from owners.services where id = $1 and not removed`, id).
		Scan(&dto.Id, &dto.OwnerId, &dto.Name, &dto.Created)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	return dto, err
}

func TestReadyz(t *testing.T) {
	env := setup(t)

	rec := testutil.Do(t, env.e, http.MethodGet, "/readyz", nil)

	require.Equal(t, http.StatusOK, rec.Code)
}

func TestGetClient(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)
	clientID := uuid.New()
	_, err := env.pool.Exec(t.Context(),
		`insert into dialogs.clients (id, display_name, language) values ($1, 'Клиент', 'ru')`, clientID)
	require.NoError(t, err)
	_, err = env.pool.Exec(t.Context(),
		`insert into dialogs.service_clients (service_id, client_id, blocked) values ($1, $2, true)`,
		serviceID, clientID)
	require.NoError(t, err)

	rec := testutil.Do(t, env.e, http.MethodGet,
		"/api/dialogs/client?id="+clientID.String()+"&serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code)
	got := testutil.DecodeJSON[dialogsapi.ServiceClientDto](t, rec)
	require.Equal(t, clientID.String(), got.ClientId)
	require.Equal(t, serviceID.String(), got.ServiceId)
	require.Equal(t, "Клиент", got.DisplayName)
	require.Equal(t, "ru", got.Language)
	require.Empty(t, got.Phone)
	require.True(t, got.Blocked)
	require.False(t, got.Restricted)
}

func TestGetClientNotFound(t *testing.T) {
	env := setup(t)
	serviceID := testutil.CreateService(t, env.pool)

	rec := testutil.Do(t, env.e, http.MethodGet,
		"/api/dialogs/client?id="+uuid.NewString()+"&serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestGetClientBadID(t *testing.T) {
	env := setup(t)

	rec := testutil.Do(t, env.e, http.MethodGet, "/api/dialogs/client?id=abc&serviceId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestNotImplemented(t *testing.T) {
	env := setup(t)

	rec := testutil.Do(t, env.e, http.MethodGet, "/api/dialogs/dialog/list", nil)

	require.Equal(t, http.StatusNotImplemented, rec.Code)
}
