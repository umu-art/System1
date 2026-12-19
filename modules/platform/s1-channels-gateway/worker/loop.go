package worker

import (
	"context"
	"log/slog"
	"time"

	"system1/platform/internal/logx"
)

type worker[T any] struct {
	pool *Pool[T]
}

func (w *worker[T]) run(ctx context.Context) {
	for ctx.Err() == nil {
		job, ok, err := w.pool.queue.Claim(ctx)
		if err != nil {
			w.pool.warn(ctx, "claim failed", err)
		}
		if err != nil || !ok {
			w.idle(ctx)
			continue
		}
		ctx := logx.With(ctx, slog.Int64(w.pool.cfg.Name+".id", job.ID), slog.Int(w.pool.cfg.Name+".attempt", job.Attempts+1))
		result, err := w.execute(ctx, job)
		w.finish(ctx, job, result, err)
	}
}

func (w *worker[T]) idle(ctx context.Context) {
	t := time.NewTimer(w.pool.cfg.Idle)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-w.pool.wake:
	case <-t.C:
	}
}
