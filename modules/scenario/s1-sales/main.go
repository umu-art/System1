package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"system1/scenario/internal/sales"
	"system1/scenario/internal/workflowhttp"
)

func main() {
	var level slog.Level
	if err := level.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))); err != nil {
		level = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	reconcile := len(os.Args) == 2 && os.Args[1] == "reconcile"
	if err := run(reconcile); err != nil {
		if reconcile {
			slog.Error("sales reconciliation failed", "failure", err)
			return
		}
		slog.Error("s1-sales stopped", "failure", err)
		os.Exit(1)
	}
}

func run(reconcile bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	db, err := workflowhttp.OpenDB(ctx)
	if err != nil {
		return errors.New("invalid or missing sales DATABASE_URL")
	}
	defer db.Close()
	s, err := sales.New(db)
	if err != nil {
		return fmt.Errorf("configure s1-sales: %w", err)
	}
	switch {
	case len(os.Args) == 1:
		return s.Serve(ctx)
	case reconcile:
		return s.Reconcile(ctx)
	default:
		return errors.New("usage: s1-sales [reconcile]")
	}
}
