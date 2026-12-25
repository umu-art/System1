package app

import (
	"crypto/ed25519"
	"log/slog"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/access"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

func newServer(cfg Config, log *slog.Logger, db database, publicKey ed25519.PublicKey, channel *service.Channel, webhook *ingress.Webhook) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, ServiceName, cfg.Env, db.ping)
	requireUser := auth.RequireActiveUser(publicKey, access.NewUsers(db.accessQueries))
	registerRoutes(e, requireUser, newHandlers(db, channel, webhook))
	return e
}
