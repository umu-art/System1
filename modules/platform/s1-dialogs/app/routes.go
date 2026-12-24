package app

import (
	"github.com/labstack/echo/v4"

	dialogsroutes "s1_dialogs_api/handlers"
)

func registerRoutes(e *echo.Echo, h handlers) {
	dialogsroutes.RouteClientAPI(e, h.client)
	dialogsroutes.RouteDialogAPI(e, h.dialog)
	dialogsroutes.RouteMessageAPI(e, h.message)
	dialogsroutes.RouteInternalAPI(e, h.internal)
}
