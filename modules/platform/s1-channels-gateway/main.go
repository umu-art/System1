package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"system1/platform/s1-channels-gateway/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx)
	stop()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("service stopped",
			slog.String("service.name", app.ServiceName),
			slog.String("exception.message", err.Error()),
		)
		os.Exit(1)
	}
}
