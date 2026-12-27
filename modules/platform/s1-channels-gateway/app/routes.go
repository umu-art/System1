package app

import (
	"github.com/labstack/echo/v4"

	gatewayroutes "s1_channels_gateway_api/handlers"
)

func registerRoutes(e *echo.Echo, requireUser echo.MiddlewareFunc, h handlers) {
	gatewayroutes.RouteChannelAPI(e, h.channel, requireUser)
	gatewayroutes.RouteWebhookAPI(e, h.webhook)
}
