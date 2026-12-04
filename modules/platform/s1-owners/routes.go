package main

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	ownersroutes "s1_owners_api/handlers"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/mail"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

func registerRoutes(e *echo.Echo, cfg Config, pool *pgxpool.Pool) {
	q := sqlc.New(pool)
	tx := service.NewTx(pool)
	tokens := service.NewTokens(cfg.JWTSecret, cfg.TokenTTL)
	e.Use(handler.RequireOwner(tokens, "GET /api/owners/me", "GET /api/owners/context"))
	ownersroutes.RouteOwnerAPI(e, handler.NewOwner(service.NewOwner(tx, q)))
	ownersroutes.RouteServiceAPI(e, handler.NewService(service.NewService(q)))
	sender := mail.NewSender(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword, cfg.MailFrom)
	codes := service.CodeSettings{
		TTL:            cfg.LoginCodeTTL,
		MaxAttempts:    cfg.LoginCodeMaxAttempts,
		ResendInterval: cfg.LoginCodeResendInterval,
	}
	auth := handler.NewAuth(service.NewAuth(q, tokens, sender, codes), cfg.TokenTTL)
	ownersroutes.RouteAuthAPI(e, auth)
	ownersroutes.RouteContextAPI(e, handler.NewContext(service.NewContext(q)))
}
