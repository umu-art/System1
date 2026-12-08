package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/caarlos0/env/v11"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/internal/pg"
	"system1/platform/s1-channels-gateway/dialogs"
	"system1/platform/s1-channels-gateway/files"
	"system1/platform/s1-channels-gateway/owners"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

const serviceName = "s1-channels-gateway"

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
	box, err := secret.New(cfg.TokenKey)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	pool, err := pg.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	tg := telegram.New(telegram.APIURL, log)
	dc := dialogs.New(cfg.DialogsURL, log)
	fc := files.New(cfg.FilesURL, log)
	rabbit := mq.New(cfg.RabbitMQURL, log, mq.QueueOutbound)
	q := sqlc.New(pool)
	oc := owners.New(cfg.OwnersURL, log)
	e := newServer(cfg, log, pool, tg, dc, oc, box)
	out := service.NewOutbound(q, tg, dc, fc, rabbit, log, service.PollRetry)
	remove := service.NewChannel(q, tg, dc, oc, box).Delete
	pollers := service.NewPollers(q, tg, box, service.NewInbound(q, dc, tg, fc, log).Handle, out, oc, remove, lockConn(pool), log,
		service.PollInterval, service.PollRetry, cfg.ChannelWorkers)

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return httpx.Serve(ctx, e, cfg.Port)
	})
	g.Go(func() error {
		return rabbit.Run(ctx)
	})
	g.Go(func() error {
		return pollers.Run(ctx)
	})
	log.Info("service started", "server.port", cfg.Port)

	if err := g.Wait(); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}

// lockConn забирает соединение из пула насовсем, чтобы блокировка ведущего не уходила вместе с ним другим запросам.
func lockConn(pool *pgxpool.Pool) service.Connect {
	return func(ctx context.Context) (sqlc.Querier, func(), error) {
		c, err := pool.Acquire(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("acquire connection: %w", err)
		}
		conn := c.Hijack()
		return sqlc.New(conn), func() { _ = conn.Close(context.Background()) }, nil
	}
}
