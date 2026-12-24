package app

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/auth"
	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/store/sqlc"
	"system1/platform/s1-owners/token"
)

// Каждый маршрут сервиса должен быть записан в одну из таблиц ниже.

type routeRequest struct {
	method, path string
	query        string
	body         any
}

func (r routeRequest) target() string {
	return r.path + r.query
}

var publicRoutes = []struct {
	method, path, target string
	want                 int
}{
	{http.MethodPost, "/api/owners/auth/code", "/api/owners/auth/code", http.StatusBadRequest},
	{http.MethodPost, "/api/owners/auth/login", "/api/owners/auth/login", http.StatusBadRequest},
	{http.MethodPost, "/api/owners/auth/logout", "/api/owners/auth/logout", http.StatusNoContent},
	{http.MethodGet, "/api/owners/oauth/:provider", "/api/owners/oauth/example", http.StatusFound},
	{http.MethodGet, "/api/owners/oauth", "/api/owners/oauth", http.StatusFound},
	{http.MethodGet, "/healthz", "/healthz", http.StatusOK},
	{http.MethodGet, "/readyz", "/readyz", http.StatusOK},
}

var foreignID = uuid.New()

// foreignDataRoutes называют чужие данные, classic получает отказ.
var foreignDataRoutes = []struct {
	routeRequest
	want int
}{
	{routeRequest{method: http.MethodPost, path: "/api/owners/owner", body: ownersapi.CreateOwnerRequest{FirstName: "Иван", LastName: "Петров", Email: "ivan@example.com"}}, http.StatusForbidden},
	{routeRequest{method: http.MethodGet, path: "/api/owners/owner", query: "?id=" + foreignID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodPut, path: "/api/owners/owner", body: ownersapi.UpdateOwnerRequest{Id: foreignID.String(), FirstName: "Иван", LastName: "Петров"}}, http.StatusNotFound},
	{routeRequest{method: http.MethodDelete, path: "/api/owners/owner", query: "?id=" + foreignID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodPost, path: "/api/owners/service", body: ownersapi.CreateServiceRequest{OwnerId: foreignID.String(), Name: "Дед Мороз"}}, http.StatusUnprocessableEntity},
	{routeRequest{method: http.MethodGet, path: "/api/owners/service", query: "?id=" + foreignID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodPut, path: "/api/owners/service", body: ownersapi.UpdateServiceRequest{Id: foreignID.String(), Name: "Дед Мороз"}}, http.StatusNotFound},
	{routeRequest{method: http.MethodDelete, path: "/api/owners/service", query: "?id=" + foreignID.String()}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/owners/service/list", query: "?ownerId=" + foreignID.String()}, http.StatusNotFound},
}

// listRoutes не называют ничьих данных, проверяется область, которую получают запросы списка и количества.
var listRoutes = []struct {
	routeRequest
	wantQueries func(all bool, ownerID uuid.UUID) []any
}{
	{routeRequest{method: http.MethodGet, path: "/api/owners/owner/list"}, func(all bool, ownerID uuid.UUID) []any {
		return []any{
			sqlc.ListOwnersParams{AllOwners: all, OwnerID: ownerID, Size: 20},
			sqlc.CountOwnersParams{AllOwners: all, OwnerID: ownerID},
		}
	}},
	{routeRequest{method: http.MethodGet, path: "/api/owners/service/list"}, func(all bool, ownerID uuid.UUID) []any {
		return []any{
			sqlc.ListServicesParams{AllOwners: all, OwnerID: ownerID, Size: 20},
			sqlc.CountServicesParams{AllOwners: all, OwnerID: ownerID},
		}
	}},
}

// ownUserRoutes касаются только самого пользователя из токена.
var ownUserRoutes = []struct {
	routeRequest
	wantQueries func(userID uuid.UUID) []any
}{
	{routeRequest{method: http.MethodGet, path: "/api/owners/me"}, func(userID uuid.UUID) []any {
		return []any{userID}
	}},
	{routeRequest{method: http.MethodPut, path: "/api/owners/me", body: ownersapi.UpdateMeRequest{FirstName: "Иван", LastName: "Петров"}}, func(userID uuid.UUID) []any {
		firstName, lastName := "Иван", "Петров"
		return []any{sqlc.UpdateOwnerParams{ID: userID, FirstName: &firstName, LastName: &lastName}}
	}},
	{routeRequest{method: http.MethodGet, path: "/api/owners/context"}, func(uuid.UUID) []any {
		return nil
	}},
}

func signedInRoutes() []routeRequest {
	var routes []routeRequest
	for _, r := range foreignDataRoutes {
		routes = append(routes, r.routeRequest)
	}
	for _, r := range listRoutes {
		routes = append(routes, r.routeRequest)
	}
	for _, r := range ownUserRoutes {
		routes = append(routes, r.routeRequest)
	}
	return routes
}

func newTestServer(t *testing.T, q *fakeQueries) (*echo.Echo, *token.Issuer) {
	t.Helper()
	tokens, err := token.NewIssuer("dGVzdC1vd25lcnMtcHJpdmF0ZS1rZXktMzItYnl0ZXM=", time.Hour)
	require.NoError(t, err)
	cfg := Config{
		JWTSecret:      "test-secret",
		OAuthProviders: oauth.Providers{"example": {AuthURL: "https://id.example/authorize"}},
		OAuthCookieTTL: time.Minute,
	}
	db := database{
		queries:       q,
		accessQueries: q,
		tx:            func(_ context.Context, fn func(sqlc.Querier) error) error { return fn(q) },
		ping:          func(context.Context) error { return nil },
	}
	return newServer(cfg, testutil.DiscardLog(), db, tokens), tokens
}

func sendWithToken(t *testing.T, e *echo.Echo, r routeRequest, token string) *httptest.ResponseRecorder {
	t.Helper()
	signedIn := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		e.ServeHTTP(w, req)
	})
	return testutil.Do(t, signedIn, r.method, r.target(), r.body)
}

func TestEveryRouteIsInTables(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	listed := map[string]bool{}
	for _, r := range publicRoutes {
		listed[r.method+" "+r.path] = true
	}
	for _, r := range signedInRoutes() {
		listed[r.method+" "+r.path] = true
	}
	var registered []string
	for _, r := range e.Routes() {
		registered = append(registered, r.Method+" "+r.Path)
	}

	require.ElementsMatch(t, registered, slices.Collect(maps.Keys(listed)))
}

func TestLoginRequiredRoutes(t *testing.T) {
	e, tokens := newTestServer(t, &fakeQueries{roleErr: pgx.ErrNoRows})
	removedUserToken, err := tokens.Issue(uuid.New(), "admin")
	require.NoError(t, err)

	for _, r := range signedInRoutes() {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.target(), r.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "token required")

			rec = sendWithToken(t, e, r, removedUserToken)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "owner not found")
		})
	}
}

func TestPublicRoutes(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	for _, tt := range publicRoutes {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := testutil.Do(t, e, tt.method, tt.target, nil)

			require.Equal(t, tt.want, rec.Code, rec.Body.String())
		})
	}
}
