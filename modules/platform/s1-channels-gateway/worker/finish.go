package worker

import (
	"context"
	"log/slog"
	"time"
)

const finishTimeout = 5 * time.Second

func (w *worker[T]) finish(ctx context.Context, job Job[T], result Result, err error) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	queue := w.pool.queue
	log := w.pool.log
	attrs := outcomeAttrs(err)

	switch {
	case result.outcome == leaseLost:
		log.WarnContext(ctx, "job lease lost", attrs...)
	case result.outcome == done:
		log.DebugContext(ctx, "job done", attrs...)
		w.logFinishError(ctx, queue.Complete(finishCtx, job))
	case ctx.Err() != nil:
		log.DebugContext(ctx, "job released", attrs...)
		w.logFinishError(ctx, queue.Release(finishCtx, job))
	case result.outcome == retry:
		log.WarnContext(ctx, "job failed, will retry", append(attrs, slog.Duration("retry.delay", result.delay))...)
		w.retry(ctx, finishCtx, job, result.delay)
	default:
		if result.outcome != fail {
			attrs = append(attrs, slog.String("job.result", "unset"))
		}
		log.ErrorContext(ctx, "job failed", attrs...)
		w.logFinishError(ctx, queue.Fail(finishCtx, job))
	}
}

func (w *worker[T]) retry(ctx, finishCtx context.Context, job Job[T], delay time.Duration) {
	if err := w.pool.queue.Retry(finishCtx, job, delay); err != nil {
		w.logFinishError(ctx, err)
		return
	}
	time.AfterFunc(delay, w.pool.Wake)
}

func (w *worker[T]) logFinishError(ctx context.Context, err error) {
	if err != nil {
		w.pool.log.WarnContext(ctx, "finish failed", slog.String("exception.message", err.Error()))
	}
}

func outcomeAttrs(err error) []any {
	if err == nil {
		return nil
	}
	return []any{slog.String("exception.message", err.Error())}
}
