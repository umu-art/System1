package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	sharedaccess "system1/platform/internal/access"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/access"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/mail"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
	"system1/platform/s1-owners/token"
)

type database struct {
	queries       sqlc.Querier
	accessQueries accesssqlc.Querier
	tx            service.Tx
	ping          func(ctx context.Context) error
}

func newDatabase(pool *pgxpool.Pool) database {
	return database{
		queries:       sqlc.New(pool),
		accessQueries: accesssqlc.New(pool),
		tx:            service.NewTx(pool),
		ping:          pool.Ping,
	}
}

// oauthCallTimeout — таймаут одного вызова провайдера OAuth, два вызова укладываются в таймаут запроса.
const oauthCallTimeout = 4 * time.Second

type handlers struct {
	owner   *handler.Owner
	service *handler.Service
	auth    *handler.Auth
	context *handler.Context
}

func newHandlers(cfg Config, log *slog.Logger, db database, tokens *token.Issuer) handlers {
	checker := access.NewChecker(sharedaccess.NewChecker(db.accessQueries), db.queries)
	allowed := service.NewAllowedEmails(cfg.AllowedEmails)
	log.Info("allowed emails", "allowed_emails.enabled", len(allowed) > 0, "allowed_emails.count", len(allowed))
	sender := mail.NewSender(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword)
	codes := service.CodeSettings{
		TTL:            cfg.LoginCodeTTL,
		MaxAttempts:    cfg.LoginCodeMaxAttempts,
		ResendInterval: cfg.LoginCodeResendInterval,
	}
	oauthClient := oauth.NewClient(httpx.NewExternalClient("oauth", oauthCallTimeout, log), oauth.Settings{
		Providers:    cfg.OAuthProviders,
		RedirectURI:  cfg.OAuthRedirectURI,
		CookieSecret: cfg.JWTSecret,
		CookieTTL:    cfg.OAuthCookieTTL,
	})
	login := service.NewLogin(db.queries, tokens, sender, codes, allowed)
	oauthLogin := service.NewOAuthLogin(db.queries, oauthClient, login)
	return handlers{
		owner:   handler.NewOwner(checker, service.NewOwner(db.tx, db.queries)),
		service: handler.NewService(checker, service.NewService(db.queries)),
		auth:    handler.NewAuth(login, oauthLogin, service.NewProfile(db.queries), cfg.TokenTTL, cfg.OAuthCookieTTL),
		context: handler.NewContext(),
	}
}
