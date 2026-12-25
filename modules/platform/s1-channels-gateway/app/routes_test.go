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

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/service"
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
	want         int
}{
	{http.MethodGet, "/healthz", http.StatusOK},
	{http.MethodGet, "/readyz", http.StatusOK},
	{http.MethodPost, "/api/channels-gateway/webhook", http.StatusBadRequest},
}

const channelPath = "/api/channels-gateway/channel"

var (
	foreignServiceID = uuid.New()
	foreignChannelID = uuid.New()

	byChannel = "?id=" + foreignChannelID.String()
)

var foreignDataRoutes = []struct {
	routeRequest
	message string
}{
	{routeRequest{method: http.MethodPost, path: channelPath, body: gatewayapi.CreateChannelRequest{ServiceId: foreignServiceID.String(), Platform: gatewayapi.CHANNELPLATFORM_TELEGRAM, Token: "111:a"}}, "service not found"},
	{routeRequest{method: http.MethodGet, path: channelPath, query: byChannel}, "channel not found"},
	{routeRequest{method: http.MethodPut, path: channelPath, body: gatewayapi.UpdateChannelRequest{Id: foreignChannelID.String(), Token: "111:a"}}, "channel not found"},
	{routeRequest{method: http.MethodDelete, path: channelPath, query: byChannel}, "channel not found"},
	{routeRequest{method: http.MethodGet, path: channelPath + "/list", query: "?serviceId=" + foreignServiceID.String()}, "service not found"},
}

func newTestServer(t *testing.T, q *fakeQueries) (*echo.Echo, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	db := database{
		queries:       q,
		accessQueries: q,
		ping:          func(context.Context) error { return nil },
	}
	channel, err := service.NewChannel(q, messenger.Adapters{}, nil, nil, service.ChannelConfig{PublicDomain: "gateway.test"})
	require.NoError(t, err)
	return newServer(Config{}, testutil.DiscardLog(), db, publicKey, channel, nil), privateKey
}

func TestEveryRouteIsInTables(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	listed := map[string]bool{}
	for _, r := range foreignDataRoutes {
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

func TestPublicRoutes(t *testing.T) {
	e, _ := newTestServer(t, &fakeQueries{})

	for _, r := range publicRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, nil)

			require.Equal(t, r.want, rec.Code, rec.Body.String())
		})
	}
}
