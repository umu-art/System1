package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"system1/scenario/internal/sales"
	"system1/scenario/internal/workflowhttp"
)

func main() {
	var level slog.Level
	if err := level.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))); err != nil {
		level = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	if err := run(); err != nil {
		slog.Error("s1-sales stopped", "failure", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if len(os.Args) == 2 && os.Args[1] == "trigger-reconcile" {
		token, err := os.ReadFile("/var/run/sales/SALES_API_TOKEN")
		if err != nil || len(token) < 32 {
			return errors.New("missing reconciliation token")
		}
		return trigger(ctx, "http://s1-sales", string(token))
	}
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
	case len(os.Args) == 2 && os.Args[1] == "reconcile":
		return s.Reconcile(ctx)
	default:
		return errors.New("usage: s1-sales [reconcile|trigger-reconcile]")
	}
}

func trigger(ctx context.Context, endpoint, token string) error {
	client := http.Client{Timeout: 55 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/sales/internal/reconcile", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("sales reconciliation request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("sales reconciliation returned HTTP %d", resp.StatusCode)
	}
	return nil
}
