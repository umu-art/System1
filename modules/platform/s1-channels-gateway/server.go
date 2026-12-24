package main

import (
	"crypto/ed25519"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

// newServer собирает Echo со всеми маршрутами сервиса, но не запускает его.
func newServer(cfg Config, log *slog.Logger, pool *pgxpool.Pool, publicKey ed25519.PublicKey, channel *service.Channel, webhook *ingress.Webhook) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, serviceName, cfg.Env, pool.Ping)
	registerRoutes(e, publicKey, channel, webhook)
	return e
}
