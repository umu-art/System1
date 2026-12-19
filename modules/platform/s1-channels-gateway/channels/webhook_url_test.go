package channels

import (
	"net/http"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	gatewayroutes "s1_channels_gateway_api/handlers"
)

type routeOnly struct{}

func (routeOnly) ReceiveUpdate(echo.Context) error { return nil }

func TestWebhookPathMatchesContract(t *testing.T) {
	e := echo.New()
	gatewayroutes.RouteWebhookAPI(e, routeOnly{})

	var routes []string
	for _, r := range e.Routes() {
		routes = append(routes, r.Method+" "+r.Path)
	}

	require.Contains(t, routes, http.MethodPost+" "+WebhookPath)
}
