package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	filesroutes "s1_files_api/handlers"
	"system1/platform/s1-files/handler"
	"system1/platform/s1-files/service"
	"system1/platform/s1-files/store/sqlc"
)

func registerRoutes(e *echo.Echo, pool *pgxpool.Pool, storage service.Storage, limiter *service.Limiter, dialogs service.Dialogs, source service.Source) {
	q := sqlc.New(pool)
	filesroutes.RouteFileAPI(e, handler.NewFile(service.NewFile(q, storage, limiter, dialogs, source)))
}
