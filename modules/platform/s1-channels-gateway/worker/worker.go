package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"system1/platform/internal/logx"
)

const finishTimeout = 5 * time.Second

var errLeaseLost = errors.New("lease lost")

type worker[T any] struct {
	pool  *Pool[T]
	owner uuid.UUID
}

func (w *worker[T]) run(ctx context.Context) {
	for ctx.Err() == nil {
		job, ok, err := w.pool.store.Claim(ctx, w.owner, w.pool.cfg.Lease)
		if err != nil {
			w.pool.warn(ctx, "claim failed", err)
		}
		if err != nil || !ok {
			w.idle(ctx)
			continue
		}
		job.Owner = w.owner
		ctx := logx.With(ctx, slog.Int64(w.pool.cfg.Name+".id", job.ID))
		w.finish(ctx, job, w.execute(ctx, job))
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

func (w *worker[T]) execute(ctx context.Context, job Job[T]) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, w.pool.cfg.Timeout)
	defer cancel()
	execCtx, lose := context.WithCancelCause(timeoutCtx)
	defer lose(nil)

	done := make(chan error, 1)
	go func() { done <- w.pool.executor.Execute(execCtx, job) }()

	heartbeat := time.NewTicker(w.pool.cfg.Heartbeat)
	defer heartbeat.Stop()
	tick := heartbeat.C
	extended := time.Now()
	for {
		select {
		case err := <-done:
			if errors.Is(context.Cause(execCtx), errLeaseLost) {
				return errLeaseLost
			}
			return err
		case <-tick:
			var ok bool
			if extended, ok = w.extend(ctx, job.ID, extended); !ok {
				w.pool.log.WarnContext(ctx, "lease lost")
				lose(errLeaseLost)
				tick = nil
			}
		}
	}
}

func (w *worker[T]) extend(ctx context.Context, id int64, extended time.Time) (time.Time, bool) {
	expires := extended.Add(w.pool.cfg.Lease - w.pool.cfg.Heartbeat)
	extendCtx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()
	started := time.Now()
	ok, err := w.pool.store.Extend(extendCtx, id, w.owner, w.pool.cfg.Lease)
	switch {
	case err == nil && ok:
		return started, true
	case err == nil:
		return extended, false
	}
	w.pool.warn(ctx, "extend lease failed", err)
	return extended, time.Now().Before(expires)
}

func (w *worker[T]) finish(ctx context.Context, job Job[T], err error) {
	if errors.Is(err, errLeaseLost) {
		return
	}
	o, delay := w.pool.decide(ctx, job.Attempts, err)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := w.pool.store.Finish(finishCtx, job.ID, w.owner, o, delay); err != nil {
		w.pool.log.WarnContext(ctx, "finish failed", slog.String("exception.message", err.Error()))
		return
	}
	if o == Retry {
		time.AfterFunc(delay, w.pool.Wake)
	}
}
