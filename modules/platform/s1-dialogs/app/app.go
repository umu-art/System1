package app

import (
	"context"
	"fmt"

	"github.com/caarlos0/env/v11"
	"golang.org/x/sync/errgroup"

	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/internal/pg"
)

const ServiceName = "s1-dialogs"

func Run(ctx context.Context) error {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log, err := logx.New(cfg.LogLevel, ServiceName, cfg.Env)
	if err != nil {
		return err
	}
	publicKey, err := auth.ParsePublicKey(cfg.JWTPublicKey)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	pool, err := pg.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	rabbit := mq.New(cfg.RabbitMQURL, log, mq.QueueInbound, mq.QueueOutbound)
	e := newServer(cfg, log, newDatabase(pool), publicKey, rabbit)

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return rabbit.Run(ctx)
	})
	g.Go(func() error {
		return httpx.Serve(ctx, e, cfg.Port)
	})
	log.Info("service started", "server.port", cfg.Port)

	if err := g.Wait(); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}
