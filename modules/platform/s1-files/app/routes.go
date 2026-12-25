package app

import (
	"github.com/labstack/echo/v4"

	filesroutes "s1_files_api/handlers"
)

func registerRoutes(e *echo.Echo, requireUser echo.MiddlewareFunc, h handlers) {
	filesroutes.RouteFileAPI(e, h.file, requireUser)
	filesroutes.RouteServiceFileAPI(e, h.serviceFile, requireUser)
	filesroutes.RouteDialogFileAPI(e, h.dialogFile, requireUser)
	filesroutes.RouteInternalAPI(e, h.internal)
}
