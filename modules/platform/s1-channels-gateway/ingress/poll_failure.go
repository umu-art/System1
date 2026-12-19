package ingress

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/worker"
)

func (p *Poller) continueAfter(ctx context.Context, bot channels.Bot, err error, failures int) bool {
	if ctx.Err() != nil {
		return false
	}
	if errors.Is(err, errLeaseLost) {
		p.log.WarnContext(ctx, errLeaseLost.Error())
		return false
	}
	p.log.WarnContext(ctx, "poll failed", slog.String("exception.message", err.Error()))
	backoff := worker.Backoff(failures, pollBackoffFirst, pollBackoffMax)
	var me *messenger.Error
	if !errors.As(err, &me) {
		return sleep(ctx, backoff)
	}
	switch me.Status {
	case http.StatusUnauthorized:
		p.opener.DisableIfUnauthorized(ctx, bot, err)
		return false
	case http.StatusConflict:
		if err := p.deleteWebhook(ctx, bot); err != nil {
			p.log.WarnContext(ctx, "delete webhook failed", slog.String("exception.message", err.Error()))
		}
		return sleep(ctx, backoff)
	case http.StatusTooManyRequests:
		return sleep(ctx, cmp.Or(me.RetryAfter, backoff))
	default:
		return sleep(ctx, backoff)
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
