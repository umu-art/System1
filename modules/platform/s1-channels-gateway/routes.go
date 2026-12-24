package main

import (
	"crypto/ed25519"

	"github.com/labstack/echo/v4"

	gatewayroutes "s1_channels_gateway_api/handlers"
	"system1/platform/internal/auth"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

func registerRoutes(e *echo.Echo, publicKey ed25519.PublicKey, channel *service.Channel, webhook *ingress.Webhook) {
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(channel), auth.RequireUser(publicKey))
	gatewayroutes.RouteWebhookAPI(e, handler.NewWebhook(webhook))
}
