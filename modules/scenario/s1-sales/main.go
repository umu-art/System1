package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"

	"system1/scenario/internal/sales"
	"system1/scenario/internal/workflowhttp"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	db, err := workflowhttp.OpenDB(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := sales.New(db)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { defer close(done); s.RunWorker(ctx) }()
	err = workflowhttp.ServeContext(ctx, s.Routes())
	stop()
	<-done
	return err
}
