package main

import (
	"github.com/labstack/echo/v4"

	gatewayroutes "s1_channels_gateway_api/handlers"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

func registerRoutes(e *echo.Echo, channel *service.Channel, webhook *ingress.Webhook) {
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(channel))
	gatewayroutes.RouteWebhookAPI(e, handler.NewWebhook(webhook))
}
