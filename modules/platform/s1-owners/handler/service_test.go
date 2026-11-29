package handler_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	ownersroutes "s1_owners_api/handlers"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

// fakeQueries подменяет базу: отдаёт заданную строку или ошибку и запоминает запрошенный id.
type fakeQueries struct {
	sqlc.Querier
	row   sqlc.OwnersService
	err   error
	id    uuid.UUID
	calls int
}

func (f *fakeQueries) GetService(_ context.Context, id uuid.UUID) (sqlc.OwnersService, error) {
	f.calls++
	f.id = id
	return f.row, f.err
}

func setupService(q *fakeQueries) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q)))
	return e
}

func getService(t *testing.T, e *echo.Echo, id string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, e, http.MethodGet, "/api/owners/service?id="+id, nil)
	return rec.Code, rec.Body.String()
}

func TestGetService(t *testing.T) {
	description := "Описание"
	row := sqlc.OwnersService{
		ID:          uuid.New(),
		OwnerID:     uuid.New(),
		Name:        "Сервис",
		Description: &description,
		Created:     time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
	}
	q := &fakeQueries{row: row}

	rec := testutil.Do(t, setupService(q), http.MethodGet, "/api/owners/service?id="+row.ID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, row.ID, q.id)
	require.Equal(t, ownersapi.ServiceDto{
		Id:          row.ID.String(),
		OwnerId:     row.OwnerID.String(),
		Name:        row.Name,
		Description: description,
		Created:     row.Created,
	}, testutil.DecodeJSON[ownersapi.ServiceDto](t, rec))
}

func TestGetServiceWithoutDescription(t *testing.T) {
	q := &fakeQueries{row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис"}}

	code, body := getService(t, setupService(q), q.row.ID.String())

	require.Equal(t, http.StatusOK, code, body)
	require.NotContains(t, body, "description")
}

func TestGetServiceNotFound(t *testing.T) {
	q := &fakeQueries{err: pgx.ErrNoRows}

	code, body := getService(t, setupService(q), uuid.NewString())

	require.Equal(t, http.StatusNotFound, code, body)
}

func TestGetServiceInvalidID(t *testing.T) {
	for name, id := range map[string]string{
		"missing":  "",
		"not uuid": "abc",
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{}

			code, body := getService(t, setupService(q), id)

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, q.calls)
		})
	}
}

func TestGetServiceDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}

	code, body := getService(t, setupService(q), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
	require.NotContains(t, body, "connection refused")
}
