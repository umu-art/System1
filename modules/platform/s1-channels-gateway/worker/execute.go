package worker

import (
	"context"
	"errors"
	"time"
)

var errLeaseLost = errors.New("lease lost")

func (w *worker[T]) execute(ctx context.Context, job Job[T]) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, w.pool.cfg.Timeout)
	defer cancel()
	execCtx, lose := context.WithCancelCause(timeoutCtx)
	defer lose(nil)

	done := make(chan error, 1)
	go func() { done <- w.pool.executor.Execute(execCtx, job) }()

	ticker := time.NewTicker(w.pool.cfg.Heartbeat)
	defer ticker.Stop()
	tick := ticker.C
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
			if extended, ok = w.heartbeat(ctx, job, extended); !ok {
				w.pool.log.WarnContext(ctx, "lease lost")
				lose(errLeaseLost)
				tick = nil
			}
		}
	}
}
