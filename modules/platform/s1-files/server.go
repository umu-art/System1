package main

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-files/storage"
)

// newServer собирает Echo со всеми маршрутами сервиса, но не запускает его.
func newServer(cfg Config, log *slog.Logger, pool *pgxpool.Pool, store *storage.Client) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, serviceName, cfg.Env, pool.Ping, store.Ping)
	registerRoutes(e)
	return e
}
