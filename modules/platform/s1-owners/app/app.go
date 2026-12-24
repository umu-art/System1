package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/pg"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/mail"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

const ServiceName = "s1-owners"

func Run(ctx context.Context) error {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log, err := logx.New(cfg.LogLevel, ServiceName, cfg.Env)
	if err != nil {
		return err
	}
	tokens, err := service.NewTokens(cfg.JWTPrivateKey, cfg.TokenTTL)
	if err != nil {
		return err
	}
	pool, err := pg.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	e := newServer(cfg, log, pool, tokens.PublicKey(), newHandlers(cfg, log, pool, tokens))
	log.Info("service started", "server.port", cfg.Port)
	if err := httpx.Serve(ctx, e, cfg.Port); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}

// oauthCallTimeout — таймаут одного вызова провайдера OAuth, два вызова укладываются в таймаут запроса.
const oauthCallTimeout = 4 * time.Second

type handlers struct {
	owner   *handler.Owner
	service *handler.Service
	auth    *handler.Auth
	context *handler.Context
}

func newHandlers(cfg Config, log *slog.Logger, pool *pgxpool.Pool, tokens *service.Tokens) handlers {
	q := sqlc.New(pool)
	tx := service.NewTx(pool)
	allowed := service.NewAllowedEmails(cfg.AllowedEmails)
	log.Info("allowed emails", "allowed_emails.enabled", len(allowed) > 0, "allowed_emails.count", len(allowed))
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
	return handlers{
		owner:   handler.NewOwner(service.NewOwner(tx, q, allowed)),
		service: handler.NewService(service.NewService(q)),
		auth:    handler.NewAuth(service.NewAuth(q, tokens, sender, codes, allowed), oauth, cfg.TokenTTL, cfg.OAuthCookieTTL),
		context: handler.NewContext(service.NewContext(q)),
	}
}
