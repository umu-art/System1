package main

import (
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/mail"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

// oauthCallTimeout — таймаут одного вызова провайдера OAuth, два вызова укладываются в таймаут запроса.
const oauthCallTimeout = 4 * time.Second

func registerRoutes(e *echo.Echo, cfg Config, pool *pgxpool.Pool, log *slog.Logger, tokens *service.Tokens) {
	q := sqlc.New(pool)
	tx := service.NewTx(pool)
	allowed := service.NewAllowedEmails(cfg.AllowedEmails)
	log.Info("allowed emails", "allowed_emails.enabled", len(allowed) > 0, "allowed_emails.count", len(allowed))
	ownersroutes.RouteOwnerAPI(e, handler.NewOwner(service.NewOwner(tx, q, allowed)))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q)))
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
		Allowed:     allowed,
	})
	authHandler := handler.NewAuth(service.NewAuth(q, tokens, sender, codes, allowed), oauth, cfg.TokenTTL, cfg.OAuthCookieTTL)
	requireUser := auth.RequireUser(tokens.PublicKey())
	ownersroutes.RouteAuthAPI(e, authHandler, handler.OnlyFor("/api/owners/me", requireUser))
	ownersroutes.RouteContextAPI(e, handler.NewContext(service.NewContext(q)), requireUser)
}
