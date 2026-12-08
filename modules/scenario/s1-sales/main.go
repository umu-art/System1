package main

import (
	"context"
	"errors"
	"log"
	"os"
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
	switch {
	case len(os.Args) == 1:
		return workflowhttp.ServeContext(ctx, s.Routes())
	case len(os.Args) == 2 && os.Args[1] == "reconcile":
		return s.Reconcile(ctx)
	default:
		return errors.New("usage: s1-sales [reconcile]")
	}
}
