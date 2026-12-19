package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

const finishTimeout = 5 * time.Second

func (w *worker[T]) finish(ctx context.Context, job Job[T], err error) {
	if errors.Is(err, errLeaseLost) {
		return
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	queue := w.pool.queue

	var stop *StopError
	var after *RetryAfterError
	switch {
	case err == nil:
		w.settled(ctx, queue.Complete(finishCtx, job))
	case ctx.Err() != nil:
		w.settled(ctx, queue.Release(finishCtx, job))
	case errors.As(err, &stop):
		w.pool.log.ErrorContext(ctx, "handle failed", slog.String("exception.message", err.Error()))
		w.settled(ctx, queue.Fail(finishCtx, job))
	case errors.As(err, &after):
		w.retry(ctx, finishCtx, job, err, after.Delay)
	default:
		delay, ok := w.pool.cfg.Backoff.Next(job.Attempts)
		if !ok {
			w.pool.log.ErrorContext(ctx, "handle failed after retries", slog.Int("attempts", job.Attempts+1), slog.String("exception.message", err.Error()))
			w.settled(ctx, queue.Fail(finishCtx, job))
			return
		}
		w.retry(ctx, finishCtx, job, err, delay)
	}
}

func (w *worker[T]) retry(ctx, finishCtx context.Context, job Job[T], err error, delay time.Duration) {
	w.pool.log.WarnContext(ctx, "handle failed, will retry", slog.Int("attempts", job.Attempts+1), slog.String("exception.message", err.Error()))
	if err := w.pool.queue.Retry(finishCtx, job, delay); err != nil {
		w.settled(ctx, err)
		return
	}
	time.AfterFunc(delay, w.pool.Wake)
}

func (w *worker[T]) settled(ctx context.Context, err error) {
	if err != nil {
		w.pool.log.WarnContext(ctx, "finish failed", slog.String("exception.message", err.Error()))
	}
}
