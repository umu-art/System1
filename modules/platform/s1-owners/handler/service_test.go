package handler_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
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

const servicePath = "/api/owners/service"

// fakeQueries подменяет базу: отдаёт заданную строку или ошибку и запоминает аргументы запросов.
type fakeQueries struct {
	sqlc.Querier
	row    sqlc.OwnersService
	err    error
	id     uuid.UUID
	calls  int
	create *sqlc.CreateServiceParams
	update *sqlc.UpdateServiceParams
	// removed — сколько сервисов «удаляет» RemoveService.
	removed int64
	list    *sqlc.ListServicesParams
	rows    []sqlc.OwnersService
	total   int64
	// countOwner — ownerId, с которым вызван CountServices.
	countOwner *uuid.UUID
}

func (f *fakeQueries) GetService(_ context.Context, id uuid.UUID) (sqlc.OwnersService, error) {
	f.calls++
	f.id = id
	return f.row, f.err
}

func (f *fakeQueries) CreateService(_ context.Context, arg sqlc.CreateServiceParams) (sqlc.OwnersService, error) {
	f.calls++
	f.create = &arg
	if f.err != nil {
		return sqlc.OwnersService{}, f.err
	}
	return sqlc.OwnersService{
		ID:          uuid.New(),
		Created:     time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
		OwnerID:     arg.OwnerID,
		Name:        arg.Name,
		Description: arg.Description,
	}, nil
}

func (f *fakeQueries) UpdateService(_ context.Context, arg sqlc.UpdateServiceParams) (sqlc.OwnersService, error) {
	f.calls++
	f.update = &arg
	if f.err != nil {
		return sqlc.OwnersService{}, f.err
	}
	row := f.row
	row.Name = arg.Name
	row.Description = arg.Description
	return row, nil
}

func (f *fakeQueries) RemoveService(_ context.Context, id uuid.UUID) (int64, error) {
	f.calls++
	f.id = id
	return f.removed, f.err
}

func (f *fakeQueries) ListServices(_ context.Context, arg sqlc.ListServicesParams) ([]sqlc.OwnersService, error) {
	f.calls++
	f.list = &arg
	return f.rows, f.err
}

func (f *fakeQueries) CountServices(_ context.Context, ownerID *uuid.UUID) (int64, error) {
	f.countOwner = ownerID
	return f.total, f.err
}

type fakeChannels struct {
	err     error
	deleted []uuid.UUID
}

func (f *fakeChannels) DeleteServiceChannels(_ context.Context, serviceID uuid.UUID) error {
	f.deleted = append(f.deleted, serviceID)
	return f.err
}

func setupService(q *fakeQueries) *echo.Echo {
	return setupServiceWith(q, &fakeChannels{})
}

func setupServiceWith(q *fakeQueries, channels *fakeChannels) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q, channels)))
	return e
}

func getService(t *testing.T, e *echo.Echo, id string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, e, http.MethodGet, servicePath+"?id="+id, nil)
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

	rec := testutil.Do(t, setupService(q), http.MethodGet, servicePath+"?id="+row.ID.String(), nil)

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

func TestCreateService(t *testing.T) {
	q := &fakeQueries{}
	ownerID := uuid.New()
	req := ownersapi.CreateServiceRequest{OwnerId: ownerID.String(), Name: " Дед Мороз ", Description: " Поздравления "}

	rec := testutil.Do(t, setupService(q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	description := "Поздравления"
	require.Equal(t, sqlc.CreateServiceParams{OwnerID: ownerID, Name: "Дед Мороз", Description: &description}, *q.create)
	dto := testutil.DecodeJSON[ownersapi.ServiceDto](t, rec)
	require.NotEmpty(t, dto.Id)
	require.Equal(t, ownersapi.ServiceDto{
		Id:          dto.Id,
		OwnerId:     ownerID.String(),
		Name:        "Дед Мороз",
		Description: "Поздравления",
		Created:     time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
	}, dto)
}

func TestCreateServiceBlankDescription(t *testing.T) {
	q := &fakeQueries{}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз", Description: "   "}

	rec := testutil.Do(t, setupService(q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Nil(t, q.create.Description)
	require.NotContains(t, rec.Body.String(), "description")
}

func TestCreateServiceInvalid(t *testing.T) {
	for name, req := range map[string]ownersapi.CreateServiceRequest{
		"missing owner": {Name: "Дед Мороз"},
		"bad owner":     {OwnerId: "abc", Name: "Дед Мороз"},
		"blank name":    {OwnerId: uuid.NewString(), Name: "  "},
		"long name":     {OwnerId: uuid.NewString(), Name: strings.Repeat("я", 1025)},
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{}

			rec := testutil.Do(t, setupService(q), http.MethodPost, servicePath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestCreateServiceOwnerNotFound(t *testing.T) {
	q := &fakeQueries{err: pgx.ErrNoRows}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз"}

	rec := testutil.Do(t, setupService(q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "owner not found")
}

func TestCreateServiceDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз"}

	rec := testutil.Do(t, setupService(q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestUpdateService(t *testing.T) {
	description := "Старое описание"
	q := &fakeQueries{row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис", Description: &description}}
	req := ownersapi.UpdateServiceRequest{Id: q.row.ID.String(), Name: " Дед Мороз ", Description: " Поздравления "}

	rec := testutil.Do(t, setupService(q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	newDescription := "Поздравления"
	require.Equal(t, sqlc.UpdateServiceParams{ID: q.row.ID, Name: "Дед Мороз", Description: &newDescription}, *q.update)
	require.Equal(t, ownersapi.ServiceDto{
		Id:          q.row.ID.String(),
		OwnerId:     q.row.OwnerID.String(),
		Name:        "Дед Мороз",
		Description: "Поздравления",
	}, testutil.DecodeJSON[ownersapi.ServiceDto](t, rec))
}

func TestUpdateServiceClearsDescription(t *testing.T) {
	description := "Старое описание"
	q := &fakeQueries{row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис", Description: &description}}
	req := ownersapi.UpdateServiceRequest{Id: q.row.ID.String(), Name: "Сервис"}

	rec := testutil.Do(t, setupService(q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Nil(t, q.update.Description)
	require.NotContains(t, rec.Body.String(), "description")
}

func TestUpdateServiceInvalid(t *testing.T) {
	for name, req := range map[string]ownersapi.UpdateServiceRequest{
		"missing id": {Name: "Дед Мороз"},
		"bad id":     {Id: "abc", Name: "Дед Мороз"},
		"blank name": {Id: uuid.NewString(), Name: "  "},
		"long name":  {Id: uuid.NewString(), Name: strings.Repeat("я", 1025)},
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{}

			rec := testutil.Do(t, setupService(q), http.MethodPut, servicePath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestUpdateServiceNotFound(t *testing.T) {
	q := &fakeQueries{err: pgx.ErrNoRows}
	req := ownersapi.UpdateServiceRequest{Id: uuid.NewString(), Name: "Дед Мороз"}

	rec := testutil.Do(t, setupService(q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestUpdateServiceDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}
	req := ownersapi.UpdateServiceRequest{Id: uuid.NewString(), Name: "Дед Мороз"}

	rec := testutil.Do(t, setupService(q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestDeleteService(t *testing.T) {
	q := &fakeQueries{removed: 1}
	channels := &fakeChannels{}
	id := uuid.New()

	rec := testutil.Do(t, setupServiceWith(q, channels), http.MethodDelete, servicePath+"?id="+id.String(), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Equal(t, id, q.id)
	require.Equal(t, []uuid.UUID{id}, channels.deleted)
}

func TestDeleteServiceChannelsError(t *testing.T) {
	q := &fakeQueries{removed: 1}
	channels := &fakeChannels{err: errors.New("delete service channels: unexpected status 502")}

	rec := testutil.Do(t, setupServiceWith(q, channels), http.MethodDelete, servicePath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "unexpected status")
	require.Zero(t, q.calls)
}

func TestDeleteServiceNotFound(t *testing.T) {
	q := &fakeQueries{removed: 0}

	rec := testutil.Do(t, setupService(q), http.MethodDelete, servicePath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestDeleteServiceInvalidID(t *testing.T) {
	q := &fakeQueries{}

	rec := testutil.Do(t, setupService(q), http.MethodDelete, servicePath+"?id=abc", nil)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Zero(t, q.calls)
}

func TestDeleteServiceDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}

	rec := testutil.Do(t, setupService(q), http.MethodDelete, servicePath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestListServices(t *testing.T) {
	row := sqlc.OwnersService{
		ID:      uuid.New(),
		OwnerID: uuid.New(),
		Name:    "Дед Мороз",
		Created: time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
	}
	q := &fakeQueries{rows: []sqlc.OwnersService{row}, total: 41}

	rec := testutil.Do(t, setupService(q), http.MethodGet,
		servicePath+"/list?ownerId="+row.OwnerID.String()+"&page=2&size=10", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.ListServicesParams{OwnerID: &row.OwnerID, Skip: 20, Size: 10}, *q.list)
	require.Equal(t, &row.OwnerID, q.countOwner)
	require.Equal(t, ownersapi.ServicePageDto{
		Items: []ownersapi.ServiceDto{{
			Id:      row.ID.String(),
			OwnerId: row.OwnerID.String(),
			Name:    row.Name,
			Created: row.Created,
		}},
		Page:  2,
		Size:  10,
		Total: 41,
	}, testutil.DecodeJSON[ownersapi.ServicePageDto](t, rec))
}

func TestListServicesDefaults(t *testing.T) {
	q := &fakeQueries{}

	rec := testutil.Do(t, setupService(q), http.MethodGet, servicePath+"/list", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.ListServicesParams{Skip: 0, Size: 20}, *q.list)
	require.Nil(t, q.countOwner)
	require.JSONEq(t, `{"items":[],"page":0,"size":20,"total":0}`, rec.Body.String())
}

func TestListServicesInvalid(t *testing.T) {
	for name, query := range map[string]string{
		"bad owner":     "ownerId=abc",
		"negative page": "page=-1",
		"zero size":     "size=0",
		"big size":      "size=101",
		"not a number":  "page=abc",
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{}

			rec := testutil.Do(t, setupService(q), http.MethodGet, servicePath+"/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestListServicesDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}

	rec := testutil.Do(t, setupService(q), http.MethodGet, servicePath+"/list", nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}
