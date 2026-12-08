package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/caarlos0/env/v11"

	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/pg"
	"system1/platform/s1-files/dialogs"
	"system1/platform/s1-files/owners"
	"system1/platform/s1-files/storage"
)

const serviceName = "s1-files"

// run собирает зависимости, запускает сервис и останавливает его по сигналу
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log, err := logx.New(cfg.LogLevel, serviceName, cfg.Env)
	if err != nil {
		return err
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

	e := newServer(cfg, log, pool, store, dialogs.New(cfg.DialogsURL, log), owners.New(cfg.OwnersURL, log))
	log.Info("service started", "server.port", cfg.Port)
	if err := httpx.Serve(ctx, e, cfg.Port); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}
