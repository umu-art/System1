package app

import (
	"context"
	"log/slog"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-files/service"
	"system1/platform/s1-files/source"
)

// Маршруты, которые передают содержимое файлов: им не подходит общий таймаут, а загрузкам — общий лимит тела.
const (
	fileImportPath        = "/api/files/file/import"
	fileUploadPath        = "/api/files/file/upload"
	fileContentPath       = "/api/files/file/content"
	serviceFileImportPath = "/api/files/service-file/import"
	serviceFileUploadPath = "/api/files/service-file/upload"
	internalImportPath    = "/internal/files/file/import"
	internalUploadPath    = "/internal/files/file/upload"
	internalContentPath   = "/internal/files/file/content"
)

type objectStorage interface {
	service.Storage
	Ping(ctx context.Context) error
}

// newServer собирает Echo со всеми маршрутами сервиса, но не запускает его.
func newServer(cfg Config, log *slog.Logger, db database, storage objectStorage) *echo.Echo {
	e := httpx.New(log,
		httpx.WithoutTimeout(fileImportPath, fileUploadPath, fileContentPath, serviceFileImportPath, serviceFileUploadPath,
			internalImportPath, internalUploadPath, internalContentPath),
		httpx.WithoutBodyLimit(fileUploadPath, serviceFileUploadPath, internalUploadPath),
	)
	httpx.Health(e, ServiceName, cfg.Env, db.ping, storage.Ping)
	registerRoutes(e, newHandlers(cfg, db, storage, source.New(log)))
	return e
}
