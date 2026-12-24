package app

import (
	"github.com/labstack/echo/v4"

	dialogsroutes "s1_dialogs_api/handlers"
)

func registerRoutes(e *echo.Echo, requireUser echo.MiddlewareFunc, h handlers) {
	dialogsroutes.RouteClientAPI(e, h.client, requireUser)
	dialogsroutes.RouteDialogAPI(e, h.dialog, requireUser)
	dialogsroutes.RouteMessageAPI(e, h.message, requireUser)
	dialogsroutes.RouteInternalAPI(e, h.internal)
}
