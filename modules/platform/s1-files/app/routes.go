package app

import (
	"github.com/labstack/echo/v4"

	filesroutes "s1_files_api/handlers"
)

func registerRoutes(e *echo.Echo, h handlers) {
	filesroutes.RouteFileAPI(e, h.file)
	filesroutes.RouteServiceFileAPI(e, h.serviceFile)
	filesroutes.RouteDialogFileAPI(e, h.dialogFile)
	filesroutes.RouteInternalAPI(e, h.internal)
}
