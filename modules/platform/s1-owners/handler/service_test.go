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
	sharedaccess "system1/platform/internal/access"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/access"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

const servicePath = "/api/owners/service"

// fakeQueries подменяет базу: отдаёт заданную строку или ошибку и запоминает аргументы запросов.
type fakeQueries struct {
	sqlc.Querier
	row         sqlc.OwnersService
	err         error
	id          uuid.UUID
	calls       int
	role        string
	roleErr     error
	roleUserIDs []uuid.UUID
	create      *sqlc.CreateServiceParams
	update      *sqlc.UpdateServiceParams
	// removed — сколько сервисов «удаляет» RemoveService.
	removed int64
	list    *sqlc.ListServicesParams
	rows    []sqlc.OwnersService
	total   int64
	count   *sqlc.CountServicesParams
	// serviceVisible и ownerVisible — ответы CanUserSeeService и CanUserSeeOwner.
	serviceVisible bool
	ownerVisible   bool
	serviceChecks  []accesssqlc.CanUserSeeServiceParams
	ownerChecks    []sqlc.CanUserSeeOwnerParams
}

func (f *fakeQueries) GetUserRole(_ context.Context, id uuid.UUID) (string, error) {
	f.roleUserIDs = append(f.roleUserIDs, id)
	return f.role, f.roleErr
}

func (f *fakeQueries) CanUserSeeService(_ context.Context, arg accesssqlc.CanUserSeeServiceParams) (bool, error) {
	f.calls++
	f.serviceChecks = append(f.serviceChecks, arg)
	return f.serviceVisible, nil
}

func (f *fakeQueries) CanUserSeeOwner(_ context.Context, arg sqlc.CanUserSeeOwnerParams) (bool, error) {
	f.calls++
	f.ownerChecks = append(f.ownerChecks, arg)
	return f.ownerVisible, nil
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

func (f *fakeQueries) CountServices(_ context.Context, arg sqlc.CountServicesParams) (int64, error) {
	f.calls++
	f.count = &arg
	return f.total, f.err
}

func setupService(t *testing.T, q *fakeQueries) *echo.Echo {
	t.Helper()
	e := httpx.New(slog.New(slog.DiscardHandler))
	requireUser := auth.RequireActiveUser(newTokens(t, testPrivateKey, testTokenTTL).PublicKey(), sharedaccess.NewUsers(q))
	checker := access.NewChecker(sharedaccess.NewChecker(q), q)
	ownersroutes.RouteServiceAPI(e, handler.NewService(checker, service.NewService(q)), requireUser)
	return e
}

func getService(t *testing.T, e *echo.Echo, id string) (int, string) {
	t.Helper()
	rec := sendAsSignedInUser(t, e, http.MethodGet, servicePath+"?id="+id, nil)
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
	q := &fakeQueries{serviceVisible: true, row: row}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet, servicePath+"?id="+row.ID.String(), nil)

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
	q := &fakeQueries{serviceVisible: true, row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис"}}

	code, body := getService(t, setupService(t, q), q.row.ID.String())

	require.Equal(t, http.StatusOK, code, body)
	require.NotContains(t, body, "description")
}

func TestGetServiceNotFound(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, err: pgx.ErrNoRows}

	code, body := getService(t, setupService(t, q), uuid.NewString())

	require.Equal(t, http.StatusNotFound, code, body)
}

func TestGetServiceInvalidID(t *testing.T) {
	for name, id := range map[string]string{
		"missing":  "",
		"not uuid": "abc",
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{}

			code, body := getService(t, setupService(t, q), id)

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, q.calls)
		})
	}
}

func TestGetServiceDBError(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, err: errors.New("connection refused")}

	code, body := getService(t, setupService(t, q), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
	require.NotContains(t, body, "connection refused")
}

func TestCreateService(t *testing.T) {
	q := &fakeQueries{ownerVisible: true}
	ownerID := uuid.New()
	req := ownersapi.CreateServiceRequest{OwnerId: ownerID.String(), Name: " Дед Мороз ", Description: " Поздравления "}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, ownerID, q.create.OwnerID)
	require.Equal(t, "Дед Мороз", q.create.Name)
	require.Equal(t, ptr("Поздравления"), q.create.Description)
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
	q := &fakeQueries{ownerVisible: true}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз", Description: "   "}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPost, servicePath, req)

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

			rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPost, servicePath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestCreateServiceOwnerNotFound(t *testing.T) {
	q := &fakeQueries{ownerVisible: true, err: pgx.ErrNoRows}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз"}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "owner not found")
}

func TestCreateServiceDBError(t *testing.T) {
	q := &fakeQueries{ownerVisible: true, err: errors.New("connection refused")}
	req := ownersapi.CreateServiceRequest{OwnerId: uuid.NewString(), Name: "Дед Мороз"}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPost, servicePath, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestUpdateService(t *testing.T) {
	description := "Старое описание"
	q := &fakeQueries{serviceVisible: true, row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис", Description: &description}}
	req := ownersapi.UpdateServiceRequest{Id: q.row.ID.String(), Name: " Дед Мороз ", Description: " Поздравления "}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, q.row.ID, q.update.ID)
	require.Equal(t, "Дед Мороз", q.update.Name)
	require.Equal(t, ptr("Поздравления"), q.update.Description)
	require.Equal(t, ownersapi.ServiceDto{
		Id:          q.row.ID.String(),
		OwnerId:     q.row.OwnerID.String(),
		Name:        "Дед Мороз",
		Description: "Поздравления",
	}, testutil.DecodeJSON[ownersapi.ServiceDto](t, rec))
}

func TestUpdateServiceClearsDescription(t *testing.T) {
	description := "Старое описание"
	q := &fakeQueries{serviceVisible: true, row: sqlc.OwnersService{ID: uuid.New(), OwnerID: uuid.New(), Name: "Сервис", Description: &description}}
	req := ownersapi.UpdateServiceRequest{Id: q.row.ID.String(), Name: "Сервис"}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPut, servicePath, req)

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

			rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPut, servicePath, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestUpdateServiceNotFound(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, err: pgx.ErrNoRows}
	req := ownersapi.UpdateServiceRequest{Id: uuid.NewString(), Name: "Дед Мороз"}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestUpdateServiceDBError(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, err: errors.New("connection refused")}
	req := ownersapi.UpdateServiceRequest{Id: uuid.NewString(), Name: "Дед Мороз"}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodPut, servicePath, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestDeleteService(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, removed: 1}
	id := uuid.New()

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodDelete, servicePath+"?id="+id.String(), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Equal(t, id, q.id)
}

func TestDeleteServiceNotFound(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, removed: 0}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodDelete, servicePath+"?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestDeleteServiceInvalidID(t *testing.T) {
	q := &fakeQueries{}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodDelete, servicePath+"?id=abc", nil)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Zero(t, q.calls)
}

func TestDeleteServiceDBError(t *testing.T) {
	q := &fakeQueries{serviceVisible: true, err: errors.New("connection refused")}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodDelete, servicePath+"?id="+uuid.NewString(), nil)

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
	q := &fakeQueries{rows: []sqlc.OwnersService{row}, total: 41, ownerVisible: true}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet,
		servicePath+"/list?ownerId="+row.OwnerID.String()+"&page=2&size=10", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, row.OwnerID, q.ownerChecks[0].OwnerID)
	require.False(t, q.list.AllOwners)
	require.Equal(t, row.OwnerID, q.list.OwnerID)
	require.EqualValues(t, 20, q.list.Skip)
	require.EqualValues(t, 10, q.list.Size)
	require.Equal(t, sqlc.CountServicesParams{OwnerID: row.OwnerID}, *q.count)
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

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet, servicePath+"/list", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Zero(t, q.list.Skip)
	require.EqualValues(t, 20, q.list.Size)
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

			rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet, servicePath+"/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestListServicesDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet, servicePath+"/list", nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestListServicesOwnerNotFound(t *testing.T) {
	q := &fakeQueries{}

	rec := sendAsSignedInUser(t, setupService(t, q), http.MethodGet, servicePath+"/list?ownerId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "owner not found")
	require.Nil(t, q.list)
}

func serviceRequests(id, ownerID uuid.UUID) map[string]requestWithExpectedResult {
	return map[string]requestWithExpectedResult{
		"get":           {http.MethodGet, servicePath + "?id=" + id.String(), nil, http.StatusOK},
		"create":        {http.MethodPost, servicePath, ownersapi.CreateServiceRequest{OwnerId: ownerID.String(), Name: "Дед Мороз"}, http.StatusCreated},
		"update":        {http.MethodPut, servicePath, ownersapi.UpdateServiceRequest{Id: id.String(), Name: "Дед Мороз"}, http.StatusOK},
		"delete":        {http.MethodDelete, servicePath + "?id=" + id.String(), nil, http.StatusNoContent},
		"list by owner": {http.MethodGet, servicePath + "/list?ownerId=" + ownerID.String(), nil, http.StatusOK},
	}
}

func TestServiceCheckUsesUserFromTokenAndRoleFromDatabase(t *testing.T) {
	serviceID, ownerID := uuid.New(), uuid.New()
	for _, tt := range []struct {
		role, tokenRole string
		admin           bool
	}{
		{"classic", "admin", false},
		{"admin", "classic", true},
	} {
		for name, req := range serviceRequests(serviceID, ownerID) {
			t.Run(tt.role+" "+name, func(t *testing.T) {
				q := &fakeQueries{role: tt.role, removed: 1, serviceVisible: true, ownerVisible: true}
				userID := uuid.New()
				token := issueToken(t, userID, tt.tokenRole)

				rec := doWithTokenBody(t, setupService(t, q), req.method, req.target, token, req.body)

				require.Equal(t, req.status, rec.Code, rec.Body.String())
				require.Equal(t, []uuid.UUID{userID}, q.roleUserIDs)
				if name == "create" || name == "list by owner" {
					require.Equal(t, []sqlc.CanUserSeeOwnerParams{{OwnerID: ownerID, UserID: userID, CanSeeAllOwners: tt.admin}}, q.ownerChecks)
					require.Empty(t, q.serviceChecks)
					return
				}
				require.Equal(t, []accesssqlc.CanUserSeeServiceParams{{ServiceID: serviceID, UserID: userID, CanSeeAllServices: tt.admin}}, q.serviceChecks)
				require.Empty(t, q.ownerChecks)
			})
		}
	}
}

func TestServiceRequestsByRemovedUserAreUnauthorized(t *testing.T) {
	requests := serviceRequests(uuid.New(), uuid.New())
	requests["list"] = requestWithExpectedResult{method: http.MethodGet, target: servicePath + "/list"}
	for name, req := range requests {
		t.Run(name, func(t *testing.T) {
			q := &fakeQueries{roleErr: pgx.ErrNoRows, removed: 1, serviceVisible: true, ownerVisible: true}

			rec := sendAsSignedInUser(t, setupService(t, q), req.method, req.target, req.body)

			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}
