package ingress

import (
	"context"
	"log/slog"
	"time"
)

func (p *Poller) keepLease(ctx context.Context, lose context.CancelFunc, lease pollLease) {
	ticker := time.NewTicker(pollHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		held, err := lease.extend(ctx, p.q)
		if err != nil {
			if ctx.Err() == nil {
				p.log.WarnContext(ctx, "extend poll lease failed", slog.String("exception.message", err.Error()))
			}
			continue
		}
		if !held {
			p.log.WarnContext(ctx, errLeaseLost.Error())
			lose()
			return
		}
	}
}
