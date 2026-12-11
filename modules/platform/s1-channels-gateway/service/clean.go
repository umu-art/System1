package service

import (
	"context"
	"log/slog"
	"time"

	"system1/platform/s1-channels-gateway/store/sqlc"
)

const (
	cleanEvery    = time.Hour
	keepProcessed = 24 * time.Hour
)

func Clean(ctx context.Context, q sqlc.Querier, log *slog.Logger) error {
	t := time.NewTicker(cleanEvery)
	defer t.Stop()
	for {
		if _, err := q.DeleteProcessedInbox(ctx, keepProcessed.Seconds()); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "delete processed inbox failed", slog.String("exception.message", err.Error()))
		}
		if _, err := q.DeleteProcessedOutbox(ctx, keepProcessed.Seconds()); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "delete processed outbox failed", slog.String("exception.message", err.Error()))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
