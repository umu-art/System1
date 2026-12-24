package app

import (
	"log/slog"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

func newServer(cfg Config, log *slog.Logger, db database, publisher service.Publisher) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, ServiceName, cfg.Env, db.ping)
	registerRoutes(e, newHandlers(log, db, publisher))
	return e
}
