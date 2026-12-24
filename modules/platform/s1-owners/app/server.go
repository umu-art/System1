package app

import (
	"crypto/ed25519"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
)

func newServer(cfg Config, log *slog.Logger, pool *pgxpool.Pool, publicKey ed25519.PublicKey, h handlers) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, ServiceName, cfg.Env, pool.Ping)
	registerRoutes(e, publicKey, h)
	return e
}
