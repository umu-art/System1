package worker

import (
	"context"
	"time"
)

func (w *worker[T]) heartbeat(ctx context.Context, job Job[T], extended time.Time) (time.Time, bool) {
	expires := extended.Add(w.pool.cfg.Lease - w.pool.cfg.Heartbeat)
	heartbeatCtx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()
	started := time.Now()
	ok, err := w.pool.queue.Heartbeat(heartbeatCtx, job)
	switch {
	case err == nil && ok:
		return started, true
	case err == nil:
		return extended, false
	}
	w.pool.warn(ctx, "heartbeat failed", err)
	return extended, time.Now().Before(expires)
}
