package ingress

import (
	"context"
	"log/slog"
	"time"
)

func (p *Poller) keepLease(ctx context.Context, lose context.CancelFunc, lease pollLease) {
	ticker := time.NewTicker(pollHeartbeat)
	defer ticker.Stop()
	extended := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		var held bool
		if extended, held = p.extendLease(ctx, lease, extended); !held {
			if ctx.Err() == nil {
				p.log.WarnContext(ctx, errLeaseLost.Error())
			}
			lose()
			return
		}
	}
}

func (p *Poller) extendLease(ctx context.Context, lease pollLease, extended time.Time) (time.Time, bool) {
	expires := extended.Add(pollLeaseDuration - pollHeartbeat)
	extendCtx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()
	started := time.Now()
	held, err := lease.extend(extendCtx, p.q)
	switch {
	case err == nil && held:
		return started, true
	case err == nil:
		return extended, false
	}
	if ctx.Err() == nil {
		p.log.WarnContext(ctx, "extend poll lease failed", slog.String("exception.message", err.Error()))
	}
	return extended, time.Now().Before(expires)
}
