package app

import (
	"crypto/ed25519"

	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/internal/auth"
	"system1/platform/s1-owners/handler"
)

func registerRoutes(e *echo.Echo, publicKey ed25519.PublicKey, h handlers) {
	ownersroutes.RouteOwnerAPI(e, h.owner)
	ownersroutes.RouteServiceAPI(e, h.service)
	requireUser := auth.RequireUser(publicKey)
	ownersroutes.RouteAuthAPI(e, h.auth, handler.OnlyFor("/api/owners/me", requireUser))
	ownersroutes.RouteContextAPI(e, h.context, requireUser)
}
