package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	filesroutes "s1_files_api/handlers"
	"system1/platform/s1-files/handler"
	"system1/platform/s1-files/service"
	"system1/platform/s1-files/store/sqlc"
)

func registerRoutes(e *echo.Echo, cfg Config, pool *pgxpool.Pool, storage service.Storage, dialogs service.Dialogs, owners service.Owners, source service.Source) {
	q := sqlc.New(pool)
	limiter := service.NewLimiter(cfg.MaxUploads, cfg.UploadQueueTimeout)
	files := service.NewFile(q, storage, limiter, cfg.StreamTimeout, dialogs, owners, source)
	filesroutes.RouteFileAPI(e, handler.NewFile(files))
	filesroutes.RouteServiceFileAPI(e, handler.NewServiceFile(files))
	filesroutes.RouteDialogFileAPI(e, handler.NewDialogFile(files))
}
