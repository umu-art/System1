package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/caarlos0/env/v11"
	"golang.org/x/sync/errgroup"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/internal/pg"
	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/dialogs"
	"system1/platform/s1-channels-gateway/files"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/messenger/max"
	"system1/platform/s1-channels-gateway/messenger/telegram"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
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

	dc := dialogs.New(cfg.DialogsURL, log)
	fc := files.New(cfg.FilesURL, log)
	rabbit := mq.New(cfg.RabbitMQURL, log, mq.QueueOutbound)
	q := sqlc.New(pool)
	adapters := messenger.Adapters{
		string(gatewayapi.CHANNELPLATFORM_TELEGRAM): telegram.New(telegram.APIURL, log),
		string(gatewayapi.CHANNELPLATFORM_MAX):      max.New(max.APIURL, log),
	}
	opener := channels.NewOpener(q, adapters, box, log)
	inboxQueue := queue.NewInbox(q, leaseDuration)
	outboxQueue := queue.NewOutbox(q, leaseDuration)
	inbox, err := worker.New(inboxQueue, service.NewInbox(q, opener, dc, fc, log), poolConfig("inbox", cfg.InboxWorkers), log)
	if err != nil {
		return err
	}
	outbox, err := worker.New(outboxQueue, service.NewOutbox(q, outboxQueue, opener, dc, fc, log), poolConfig("outbox", cfg.OutboxWorkers), log)
	if err != nil {
		return err
	}
	consumer := ingress.NewConsumer(pool, outboxQueue, rabbit, outbox.Wake, log)
	modes := messenger.ReceiveModes{
		string(gatewayapi.CHANNELPLATFORM_TELEGRAM): cfg.TelegramReceiveMode,
		string(gatewayapi.CHANNELPLATFORM_MAX):      cfg.MaxReceiveMode,
	}
	poller, err := ingress.NewPoller(pool, inboxQueue, opener, inbox.Wake, log, ingress.PollerConfig{
		Platforms:    modes.Platforms(messenger.ReceivePolling),
		PublicDomain: cfg.PublicDomain,
	})
	if err != nil {
		return err
	}
	channelService, err := service.NewChannel(q, adapters, dc, box, service.ChannelConfig{
		PublicDomain: cfg.PublicDomain,
		ReceiveModes: modes,
	})
	if err != nil {
		return err
	}
	e := newServer(cfg, log, pool, channelService, ingress.NewWebhook(pool, inboxQueue, adapters, inbox.Wake, log))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return httpx.Serve(ctx, e, cfg.Port)
	})
	g.Go(func() error {
		return inbox.Run(ctx)
	})
	g.Go(func() error {
		return rabbit.Run(ctx)
	})
	g.Go(func() error {
		return outbox.Run(ctx)
	})
	g.Go(func() error {
		return consumer.Run(ctx)
	})
	g.Go(func() error {
		return poller.Run(ctx)
	})
	g.Go(func() error {
		return queue.Clean(ctx, q, log)
	})
	g.Go(func() error {
		return channelService.Sweep(ctx, log)
	})
	g.Go(func() error {
		_ = channelService.RegisterWebhooks(ctx, log)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(webhookReregisterDelay):
		}
		return channelService.RegisterWebhooks(ctx, log)
	})
	log.Info("service started", "server.port", cfg.Port)

	if err := g.Wait(); err != nil {
		return err
	}
	log.Info("service stopped")
	return nil
}

const leaseDuration = 30 * time.Second

const webhookReregisterDelay = 5 * time.Minute

func poolConfig(name string, workers int) worker.Config {
	return worker.Config{
		Name:      name,
		Workers:   workers,
		Lease:     leaseDuration,
		Heartbeat: 10 * time.Second,
		Timeout:   5 * time.Minute,
		Idle:      5 * time.Second,
	}
}
