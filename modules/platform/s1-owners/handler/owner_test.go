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
	"github.com/jackc/pgx/v5/pgconn"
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

const ownerPath = "/api/owners/owner"

// fakeOwners подменяет базу владельцев: запоминает аргументы и отдаёт заданную строку или ошибку.
type fakeOwners struct {
	sqlc.Querier
	err    error
	calls  int
	create *sqlc.CreateOwnerParams
	row    sqlc.GetOwnerRow
	id     uuid.UUID
	update *sqlc.UpdateOwnerParams
	// removed — сколько владельцев «удаляет» RemoveOwner.
	removed         int64
	removedServices []uuid.UUID
	inTx            bool
	list            *sqlc.ListOwnersParams
	serviceIDs      []uuid.UUID
	serviceIDsErr   error
	rows            []sqlc.ListOwnersRow
	total           int64
}

func (f *fakeOwners) CreateOwner(_ context.Context, arg sqlc.CreateOwnerParams) (sqlc.CreateOwnerRow, error) {
	f.calls++
	f.create = &arg
	if f.err != nil {
		return sqlc.CreateOwnerRow{}, f.err
	}
	return sqlc.CreateOwnerRow{
		ID:        uuid.New(),
		Created:   time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
		FirstName: arg.FirstName,
		LastName:  arg.LastName,
		Email:     arg.Email,
	}, nil
}

func (f *fakeOwners) GetOwner(_ context.Context, id uuid.UUID) (sqlc.GetOwnerRow, error) {
	f.calls++
	f.id = id
	return f.row, f.err
}

func (f *fakeOwners) UpdateOwner(_ context.Context, arg sqlc.UpdateOwnerParams) (sqlc.UpdateOwnerRow, error) {
	f.calls++
	f.update = &arg
	if f.err != nil {
		return sqlc.UpdateOwnerRow{}, f.err
	}
	row := f.row
	row.FirstName = arg.FirstName
	row.LastName = arg.LastName
	return sqlc.UpdateOwnerRow(row), nil
}

func (f *fakeOwners) RemoveOwner(_ context.Context, id uuid.UUID) (int64, error) {
	f.calls++
	f.id = id
	return f.removed, f.err
}

func (f *fakeOwners) ListOwnerServiceIDs(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.serviceIDs, f.serviceIDsErr
}

func (f *fakeOwners) RemoveOwnerServices(_ context.Context, ownerID uuid.UUID) error {
	if !f.inTx {
		return errors.New("remove services outside transaction")
	}
	f.removedServices = append(f.removedServices, ownerID)
	return nil
}

func (f *fakeOwners) ListOwners(_ context.Context, arg sqlc.ListOwnersParams) ([]sqlc.ListOwnersRow, error) {
	f.calls++
	f.list = &arg
	return f.rows, f.err
}

func (f *fakeOwners) CountOwners(context.Context) (int64, error) {
	return f.total, f.err
}

// fakeTx выполняет fn сразу на фейке базы и отмечает, что запросы идут внутри транзакции.
func fakeTx(q *fakeOwners) service.Tx {
	return func(_ context.Context, fn func(q sqlc.Querier) error) error {
		q.inTx = true
		defer func() { q.inTx = false }()
		return fn(q)
	}
}

func setupOwner(q *fakeOwners) *echo.Echo {
	return setupOwnerWith(q, &fakeChannels{})
}

func setupOwnerWith(q *fakeOwners, channels *fakeChannels) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	ownersroutes.RouteOwnerAPI(e, handler.NewOwner(service.NewOwner(fakeTx(q), q, channels)))
	return e
}

func newOwnerRequest() ownersapi.CreateOwnerRequest {
	return ownersapi.CreateOwnerRequest{
		FirstName: "Иван",
		LastName:  "Петров",
		Email:     "ivan@example.com",
	}
}

func TestCreateOwner(t *testing.T) {
	q := &fakeOwners{}
	req := newOwnerRequest()
	req.FirstName = "  Иван "

	rec := testutil.Do(t, setupOwner(q), http.MethodPost, ownerPath, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, ptr("Иван"), q.create.FirstName)
	dto := testutil.DecodeJSON[ownersapi.OwnerDto](t, rec)
	require.NotEmpty(t, dto.Id)
	require.Equal(t, ownersapi.OwnerDto{
		Id:        dto.Id,
		FirstName: "Иван",
		LastName:  "Петров",
		Email:     "ivan@example.com",
		Created:   time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
	}, dto)
}

func TestCreateOwnerInvalid(t *testing.T) {
	for name, change := range map[string]func(r *ownersapi.CreateOwnerRequest){
		"blank first name": func(r *ownersapi.CreateOwnerRequest) { r.FirstName = "   " },
		"long last name":   func(r *ownersapi.CreateOwnerRequest) { r.LastName = strings.Repeat("я", 256) },
		"missing email":    func(r *ownersapi.CreateOwnerRequest) { r.Email = "" },
		"bad email":        func(r *ownersapi.CreateOwnerRequest) { r.Email = "ivan.example.com" },
		"email with name":  func(r *ownersapi.CreateOwnerRequest) { r.Email = "Ivan <ivan@example.com>" },
		"long email":       func(r *ownersapi.CreateOwnerRequest) { r.Email = strings.Repeat("a", 250) + "@x.com" },
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeOwners{}
			req := newOwnerRequest()
			change(&req)

			rec := testutil.Do(t, setupOwner(q), http.MethodPost, ownerPath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestCreateOwnerConflict(t *testing.T) {
	q := &fakeOwners{err: &pgconn.PgError{Code: "23505", ConstraintName: "uk_owners_email"}}

	rec := testutil.Do(t, setupOwner(q), http.MethodPost, ownerPath, newOwnerRequest())

	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "email already taken")
}

func TestCreateOwnerDBError(t *testing.T) {
	q := &fakeOwners{err: errors.New("connection refused")}

	rec := testutil.Do(t, setupOwner(q), http.MethodPost, ownerPath, newOwnerRequest())

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func newOwnerRow() sqlc.GetOwnerRow {
	return sqlc.GetOwnerRow{
		ID:        uuid.New(),
		Created:   time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
		FirstName: ptr("Иван"),
		LastName:  ptr("Петров"),
		Email:     "ivan@example.com",
	}
}

func ptr(s string) *string { return &s }

func TestGetOwner(t *testing.T) {
	q := &fakeOwners{row: newOwnerRow()}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"?id="+q.row.ID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, q.row.ID, q.id)
	require.Equal(t, ownersapi.OwnerDto{
		Id:        q.row.ID.String(),
		FirstName: "Иван",
		LastName:  "Петров",
		Email:     q.row.Email,
		Created:   q.row.Created,
	}, testutil.DecodeJSON[ownersapi.OwnerDto](t, rec))
}

func TestGetOwnerWithoutProfile(t *testing.T) {
	row := newOwnerRow()
	row.FirstName, row.LastName = nil, nil
	q := &fakeOwners{row: row}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"?id="+row.ID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "firstName")
	require.NotContains(t, rec.Body.String(), "lastName")
}

func TestGetOwnerNotFound(t *testing.T) {
	q := &fakeOwners{err: pgx.ErrNoRows}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestGetOwnerInvalidID(t *testing.T) {
	for name, id := range map[string]string{
		"missing":  "",
		"not uuid": "abc",
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeOwners{}

			rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"?id="+id, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestGetOwnerDBError(t *testing.T) {
	q := &fakeOwners{err: errors.New("connection refused")}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestUpdateOwner(t *testing.T) {
	q := &fakeOwners{row: newOwnerRow()}
	req := ownersapi.UpdateOwnerRequest{Id: q.row.ID.String(), FirstName: " Пётр ", LastName: "Иванов"}

	rec := testutil.Do(t, setupOwner(q), http.MethodPut, ownerPath, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.UpdateOwnerParams{ID: q.row.ID, FirstName: ptr("Пётр"), LastName: ptr("Иванов")}, *q.update)
	dto := testutil.DecodeJSON[ownersapi.OwnerDto](t, rec)
	require.Equal(t, "Пётр", dto.FirstName)
	require.Equal(t, "Иванов", dto.LastName)
	require.Equal(t, "ivan@example.com", dto.Email)
}

func TestUpdateOwnerInvalid(t *testing.T) {
	for name, req := range map[string]ownersapi.UpdateOwnerRequest{
		"missing id":       {FirstName: "Пётр", LastName: "Иванов"},
		"bad id":           {Id: "abc", FirstName: "Пётр", LastName: "Иванов"},
		"blank first name": {Id: uuid.NewString(), FirstName: " ", LastName: "Иванов"},
		"long last name":   {Id: uuid.NewString(), FirstName: "Пётр", LastName: strings.Repeat("я", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeOwners{}

			rec := testutil.Do(t, setupOwner(q), http.MethodPut, ownerPath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestUpdateOwnerNotFound(t *testing.T) {
	q := &fakeOwners{err: pgx.ErrNoRows}
	req := ownersapi.UpdateOwnerRequest{Id: uuid.NewString(), FirstName: "Пётр", LastName: "Иванов"}

	rec := testutil.Do(t, setupOwner(q), http.MethodPut, ownerPath, req)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestDeleteOwner(t *testing.T) {
	serviceIDs := []uuid.UUID{uuid.New(), uuid.New()}
	q := &fakeOwners{removed: 1, serviceIDs: serviceIDs}
	channels := &fakeChannels{}
	id := uuid.New()

	rec := testutil.Do(t, setupOwnerWith(q, channels), http.MethodDelete, ownerPath+"?id="+id.String(), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Equal(t, id, q.id)
	require.Equal(t, []uuid.UUID{id}, q.removedServices)
	require.Equal(t, serviceIDs, channels.deleted)
}

func TestDeleteOwnerChannelsError(t *testing.T) {
	serviceIDs := []uuid.UUID{uuid.New(), uuid.New()}
	q := &fakeOwners{removed: 1, serviceIDs: serviceIDs}
	channels := &fakeChannels{err: errors.New("delete service channels: unexpected status 502")}

	rec := testutil.Do(t, setupOwnerWith(q, channels), http.MethodDelete, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, serviceIDs[:1], channels.deleted)
	require.Zero(t, q.calls)
	require.Empty(t, q.removedServices)
}

func TestDeleteOwnerListServicesError(t *testing.T) {
	q := &fakeOwners{removed: 1, serviceIDsErr: errors.New("connection refused")}
	channels := &fakeChannels{}

	rec := testutil.Do(t, setupOwnerWith(q, channels), http.MethodDelete, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, channels.deleted)
	require.Zero(t, q.calls)
}

func TestDeleteOwnerNotFound(t *testing.T) {
	q := &fakeOwners{removed: 0}

	rec := testutil.Do(t, setupOwner(q), http.MethodDelete, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Empty(t, q.removedServices)
}

func TestDeleteOwnerInvalidID(t *testing.T) {
	q := &fakeOwners{}

	rec := testutil.Do(t, setupOwner(q), http.MethodDelete, ownerPath+"?id=abc", nil)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Zero(t, q.calls)
}

func TestDeleteOwnerDBError(t *testing.T) {
	q := &fakeOwners{err: errors.New("connection refused")}

	rec := testutil.Do(t, setupOwner(q), http.MethodDelete, ownerPath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestListOwners(t *testing.T) {
	row := newOwnerRow()
	q := &fakeOwners{rows: []sqlc.ListOwnersRow{sqlc.ListOwnersRow(row)}, total: 41}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"/list?page=2&size=10", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.ListOwnersParams{Skip: 20, Size: 10}, *q.list)
	require.Equal(t, ownersapi.OwnerPageDto{
		Items: []ownersapi.OwnerDto{{
			Id:        row.ID.String(),
			FirstName: "Иван",
			LastName:  "Петров",
			Email:     row.Email,
			Created:   row.Created,
		}},
		Page:  2,
		Size:  10,
		Total: 41,
	}, testutil.DecodeJSON[ownersapi.OwnerPageDto](t, rec))
}

func TestListOwnersDefaults(t *testing.T) {
	q := &fakeOwners{}

	rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"/list", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.ListOwnersParams{Skip: 0, Size: 20}, *q.list)
	require.JSONEq(t, `{"items":[],"page":0,"size":20,"total":0}`, rec.Body.String())
}

func TestListOwnersInvalid(t *testing.T) {
	for name, query := range map[string]string{
		"negative page": "page=-1",
		"zero size":     "size=0",
		"big size":      "size=101",
		"not a number":  "page=abc",
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeOwners{}

			rec := testutil.Do(t, setupOwner(q), http.MethodGet, ownerPath+"/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}
