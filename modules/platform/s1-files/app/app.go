package app

import (
	"context"
	"fmt"

	"github.com/caarlos0/env/v11"

	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/pg"
	"system1/platform/s1-files/storage"
)

const ServiceName = "s1-files"

// Run собирает зависимости, запускает сервис и останавливает его по сигналу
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

	store := storage.New(storage.Config{
		Endpoint:  cfg.S3Endpoint,
		Region:    cfg.S3Region,
		Bucket:    cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey,
		SecretKey: cfg.S3SecretKey,
	})

	e := newServer(cfg, log, newDatabase(pool), publicKey, store)
	log.Info("service started", "server.port", cfg.Port)
	if err := httpx.Serve(ctx, e, cfg.Port); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}
