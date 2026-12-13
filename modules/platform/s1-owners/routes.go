package main

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/gateway"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/mail"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

// oauthCallTimeout — таймаут одного вызова провайдера OAuth, два вызова укладываются в таймаут запроса.
const oauthCallTimeout = 4 * time.Second

func registerRoutes(e *echo.Echo, cfg Config, pool *pgxpool.Pool, log *slog.Logger) {
	q := sqlc.New(pool)
	tx := service.NewTx(pool)
	tokens := service.NewTokens(cfg.JWTSecret, cfg.TokenTTL)
	e.Use(handler.RequireOwner(tokens, "GET /api/owners/me", "PUT /api/owners/me", "GET /api/owners/context"))
	channels := gateway.New(cfg.ChannelsGatewayURL, log)
	ownersroutes.RouteOwnerAPI(e, handler.NewOwner(service.NewOwner(tx, q, channels)))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q, channels)))
	sender := mail.NewSender(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword)
	codes := service.CodeSettings{
		TTL:            cfg.LoginCodeTTL,
		MaxAttempts:    cfg.LoginCodeMaxAttempts,
		ResendInterval: cfg.LoginCodeResendInterval,
	}
	oauth := service.NewOAuth(q, tokens, httpx.NewExternalClient("oauth", oauthCallTimeout, log), service.OAuthSettings{
		Providers:   cfg.OAuthProviders,
		RedirectURI: cfg.OAuthRedirectURI,
		Secret:      cfg.JWTSecret,
		CookieTTL:   cfg.OAuthCookieTTL,
	})
	auth := handler.NewAuth(service.NewAuth(q, tokens, sender, codes), oauth, cfg.TokenTTL, cfg.OAuthCookieTTL)
	ownersroutes.RouteAuthAPI(e, auth)
	ownersroutes.RouteContextAPI(e, handler.NewContext(service.NewContext(q)))
}
