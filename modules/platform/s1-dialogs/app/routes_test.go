package app

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

type fakeQueries struct {
	sqlc.Querier
	role    string
	roleErr error
}

func (f *fakeQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, f.roleErr
}

func (f *fakeQueries) CanUserSeeService(context.Context, accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return false, nil
}

type fakePublisher struct{}

func (fakePublisher) Publish(context.Context, string, string, []byte) error {
	return nil
}

type routeRequest struct {
	method, path string
	query        string
	body         any
}

func (r routeRequest) target() string {
	return r.path + r.query
}

var (
	someID         = uuid.NewString()
	byIDAndService = "?id=" + someID + "&serviceId=" + someID
	byService      = "?serviceId=" + someID
	serviceClient  = dialogsapi.ServiceClientRequest{ClientId: someID, ServiceId: someID}
)

var signedInRoutes = []struct {
	routeRequest
	adminOnly bool
}{
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client", body: dialogsapi.CreateClientRequest{DisplayName: "Маша"}}, true},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/client", query: byIDAndService}, false},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/client/list", query: byService}, false},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client/block", body: serviceClient}, false},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client/unblock", body: serviceClient}, false},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/dialog", body: dialogsapi.CreateDialogRequest{ClientId: someID, ServiceId: someID, Type: dialogsapi.DIALOGTYPE_PRIVATE}}, true},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/dialog", query: byIDAndService}, false},
	{routeRequest{method: http.MethodDelete, path: "/api/dialogs/dialog", query: byIDAndService}, false},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/dialog/list", query: byService}, false},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/message", body: dialogsapi.CreateMessageRequest{DialogId: someID, Direction: dialogsapi.MESSAGEDIRECTION_OUTBOUND, Text: "Здравствуйте"}}, false},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/message", query: byIDAndService}, false},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/message/list", query: byService}, false},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/message/processed", body: dialogsapi.MessageRequest{MessageId: someID}}, true},
}

var removedRoutes = []struct {
	method, path string
}{
	{http.MethodPut, "/api/dialogs/client"},
	{http.MethodPost, "/api/dialogs/dialog/client-blocked"},
	{http.MethodPost, "/api/dialogs/dialog/client-unblocked"},
	{http.MethodPost, "/api/dialogs/dialog/remove-batch"},
	{http.MethodPost, "/api/dialogs/message/delivery"},
	{http.MethodPost, "/api/dialogs/message/take"},
}

var internalRoutes = []struct {
	method, path string
}{
	{http.MethodPost, "/internal/dialogs/client"},
	{http.MethodPut, "/internal/dialogs/client"},
	{http.MethodPost, "/internal/dialogs/dialog"},
	{http.MethodPost, "/internal/dialogs/dialog/client-blocked"},
	{http.MethodPost, "/internal/dialogs/dialog/client-unblocked"},
	{http.MethodPost, "/internal/dialogs/dialog/remove-batch"},
	{http.MethodPost, "/internal/dialogs/message"},
	{http.MethodPost, "/internal/dialogs/message/delivery"},
	{http.MethodPost, "/internal/dialogs/message/take"},
	{http.MethodPost, "/internal/dialogs/message/processed"},
}

func newTestServer(t *testing.T, q *fakeQueries) (*echo.Echo, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	db := database{
		queries:       q,
		accessQueries: q,
		tx:            func(_ context.Context, fn func(sqlc.Querier) error) error { return fn(q) },
		ping:          func(context.Context) error { return nil },
	}
	return newServer(Config{}, testutil.DiscardLog(), db, publicKey, fakePublisher{}), privateKey
}

func TestLoginRequiredRoutes(t *testing.T) {
	e, key := newTestServer(t, &fakeQueries{roleErr: pgx.ErrNoRows})
	removedUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range signedInRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.target(), r.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "token required")

			rec = testutil.Do(t, removedUser, r.method, r.target(), r.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "owner not found")
		})
	}
}

func TestAdminOnlyRoutes(t *testing.T) {
	e, key := newTestServer(t, &fakeQueries{role: "classic"})
	classicUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range signedInRoutes {
		if !r.adminOnly {
			continue
		}
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			rec := testutil.Do(t, classicUser, r.method, r.target(), r.body)

			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		})
	}
}

func TestRemovedRoutes(t *testing.T) {
	e, key := newTestServer(t, &fakeQueries{role: "admin"})
	admin := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range removedRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, admin, r.method, r.path, map[string]any{})

			require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, rec.Code, rec.Body.String())
		})
	}
}

func TestInternalRoutesWithoutToken(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	for _, r := range internalRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, map[string]any{})

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestHealthRoutes(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			rec := testutil.Do(t, e, http.MethodGet, path, nil)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}
