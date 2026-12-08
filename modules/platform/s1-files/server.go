package main

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
	"system1/platform/s1-files/source"
	"system1/platform/s1-files/storage"
)

// Маршруты, которые передают содержимое файлов: им не подходит общий таймаут, а загрузкам — общий лимит тела.
const (
	fileImportPath        = "/api/files/file/import"
	fileUploadPath        = "/api/files/file/upload"
	fileContentPath       = "/api/files/file/content"
	serviceFileImportPath = "/api/files/service-file/import"
	serviceFileUploadPath = "/api/files/service-file/upload"
)

// newServer собирает Echo со всеми маршрутами сервиса, но не запускает его.
func newServer(cfg Config, log *slog.Logger, pool *pgxpool.Pool, store *storage.Client, dialogs service.Dialogs) *echo.Echo {
	e := httpx.New(log,
		httpx.WithoutTimeout(fileImportPath, fileUploadPath, fileContentPath, serviceFileImportPath, serviceFileUploadPath),
		httpx.WithoutBodyLimit(fileUploadPath, serviceFileUploadPath),
	)
	httpx.Health(e, serviceName, cfg.Env, pool.Ping, store.Ping)
	limiter := service.NewLimiter(cfg.MaxUploads, cfg.UploadQueueTimeout, cfg.StreamTimeout)
	registerRoutes(e, pool, store, limiter, dialogs, source.New(log))
	return e
}
