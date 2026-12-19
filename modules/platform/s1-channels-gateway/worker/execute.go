package worker

import (
	"context"
	"errors"
	"time"
)

var ErrLeaseLost = errors.New("lease lost")

type execution struct {
	result Result
	err    error
}

func (w *worker[T]) execute(ctx context.Context, job Job[T]) (Result, error) {
	timeoutCtx, cancel := context.WithTimeout(ctx, w.pool.cfg.Timeout)
	defer cancel()
	execCtx, lose := context.WithCancelCause(timeoutCtx)
	defer lose(nil)

	done := make(chan execution, 1)
	go func() {
		result, err := w.pool.executor.Execute(execCtx, job)
		done <- execution{result: result, err: err}
	}()

	ticker := time.NewTicker(w.pool.cfg.Heartbeat)
	defer ticker.Stop()
	tick := ticker.C
	extended := time.Now()
	for {
		select {
		case e := <-done:
			if errors.Is(context.Cause(execCtx), ErrLeaseLost) || errors.Is(e.err, ErrLeaseLost) {
				return Result{outcome: leaseLost}, ErrLeaseLost
			}
			return e.result, e.err
		case <-tick:
			var ok bool
			if extended, ok = w.heartbeat(ctx, job, extended); !ok {
				lose(ErrLeaseLost)
				tick = nil
			}
		}
	}
}
