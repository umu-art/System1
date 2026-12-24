package app

import (
	"log/slog"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/access"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/token"
)

func newServer(cfg Config, log *slog.Logger, db database, tokens *token.Issuer) *echo.Echo {
	e := httpx.New(log)
	httpx.Health(e, ServiceName, cfg.Env, db.ping)
	requireUser := auth.RequireActiveUser(tokens.PublicKey(), access.NewUsers(db.accessQueries))
	registerRoutes(e, requireUser, newHandlers(cfg, log, db, tokens))
	return e
}
