package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	"system1/scenario/internal/executor"
	"system1/scenario/internal/paymentconfig"
	"system1/scenario/internal/workflowhttp"
)

func main() {
	if err := start(); err != nil {
		log.Fatal(err)
	}
}

func start() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := executor.HTTPRequestsPerMinute(); err != nil {
		return err
	}
	policy, err := paymentconfig.Invoice()
	if err != nil {
		return err
	}
	db, err := workflowhttp.OpenDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()

	group, ctx := errgroup.WithContext(ctx)
	var messaging *executor.Messaging
	if rabbitURL := os.Getenv("RABBITMQ_URL"); rabbitURL != "" {
		messaging, err = executor.NewMessaging(db, os.Getenv("DIALOGS_URL"), rabbitURL)
		if err != nil {
			return err
		}
		group.Go(func() error { return messaging.Run(ctx) })
	}
	group.Go(func() error { return executor.RunHTTPPoller(ctx, db) })
	group.Go(func() error { return executor.RunHTTPRequests(ctx, db) })
	server := executor.NewServer(db, messaging)
	group.Go(func() error {
		return workflowhttp.ServeContext(ctx, server, paymentconfig.WriteTimeout(policy.Timeout))
	})
	return group.Wait()
}
