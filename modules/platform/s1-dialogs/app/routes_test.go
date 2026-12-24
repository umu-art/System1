package app

import (
	"context"
	"crypto/ed25519"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

type routeRequest struct {
	method, path string
	query        string
	body         any
}

func (r routeRequest) target() string {
	return r.path + r.query
}

var publicRoutes = []struct {
	method, path string
}{
	{http.MethodGet, "/healthz"},
	{http.MethodGet, "/readyz"},
}

var (
	foreignServiceID = uuid.New()
	foreignClientID  = uuid.New()
	foreignDialogID  = uuid.New()
	foreignMessageID = uuid.New()

	byService            = "?serviceId=" + foreignServiceID.String()
	serviceClientRequest = dialogsapi.ServiceClientRequest{ClientId: foreignClientID.String(), ServiceId: foreignServiceID.String()}
)

var foreignDataRoutes = []struct {
	routeRequest
	want int
}{
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client", body: dialogsapi.CreateClientRequest{DisplayName: "Маша"}}, http.StatusForbidden},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/client", query: byService + "&id=" + foreignClientID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/client/list", query: byService}, http.StatusNotFound},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client/block", body: serviceClientRequest}, http.StatusUnprocessableEntity},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/client/unblock", body: serviceClientRequest}, http.StatusUnprocessableEntity},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/dialog", body: dialogsapi.CreateDialogRequest{ClientId: foreignClientID.String(), ServiceId: foreignServiceID.String(), Type: dialogsapi.DIALOGTYPE_PRIVATE}}, http.StatusForbidden},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/dialog", query: byService + "&id=" + foreignDialogID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodDelete, path: "/api/dialogs/dialog", query: byService + "&id=" + foreignDialogID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/dialog/list", query: byService}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/dialog/list", query: byService + "&clientId=" + foreignClientID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/message", body: dialogsapi.CreateMessageRequest{DialogId: foreignDialogID.String(), Direction: dialogsapi.MESSAGEDIRECTION_OUTBOUND, Text: "Здравствуйте"}}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/message", query: byService + "&id=" + foreignMessageID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/message/list", query: byService}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/dialogs/message/list", query: byService + "&dialogId=" + foreignDialogID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodPost, path: "/api/dialogs/message/processed", body: dialogsapi.MessageRequest{MessageId: foreignMessageID.String()}}, http.StatusForbidden},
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

func TestEveryRouteIsInTables(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	listed := map[string]bool{}
	for _, r := range foreignDataRoutes {
		listed[r.method+" "+r.path] = true
	}
	for _, r := range internalRoutes {
		listed[r.method+" "+r.path] = true
	}
	for _, r := range publicRoutes {
		listed[r.method+" "+r.path] = true
	}
	var registered []string
	for _, r := range e.Routes() {
		registered = append(registered, r.Method+" "+r.Path)
	}

	require.ElementsMatch(t, registered, slices.Collect(maps.Keys(listed)))
}

func TestLoginRequiredRoutes(t *testing.T) {
	e, key := newTestServer(t, &fakeQueries{roleErr: pgx.ErrNoRows})
	removedUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range foreignDataRoutes {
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

func TestPublicRoutes(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	for _, r := range publicRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, nil)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}
