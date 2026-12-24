package app

import (
	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/s1-owners/handler"
)

func registerRoutes(e *echo.Echo, requireUser echo.MiddlewareFunc, h handlers) {
	ownersroutes.RouteOwnerAPI(e, h.owner, requireUser)
	ownersroutes.RouteServiceAPI(e, h.service, requireUser)
	ownersroutes.RouteAuthAPI(e, h.auth, handler.OnlyFor("/api/owners/me", requireUser))
	ownersroutes.RouteContextAPI(e, h.context, requireUser)
}
