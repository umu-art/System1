package ingress

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/channels"
)

func (p *Poller) hold(ctx context.Context, lease pollLease) {
	ctx = logx.With(ctx, slog.String("channel.id", lease.ChannelID.String()))
	ctx, cancel := context.WithCancel(ctx)
	var heartbeat sync.WaitGroup
	heartbeat.Go(func() { p.keepLease(ctx, cancel, lease) })
	defer func() {
		cancel()
		heartbeat.Wait()
		if err := lease.release(ctx, p.q); err != nil {
			p.log.WarnContext(ctx, "release poll lease failed", slog.String("exception.message", err.Error()))
		}
	}()

	termEnd := time.Now().Add(pollTerm + rand.N(pollTermJitter))
	webhookDeleted := false
	for ctx.Err() == nil && time.Now().Before(termEnd) {
		bot, err := p.opener.Open(ctx, lease.ChannelID)
		if errors.Is(err, channels.ErrNotFound) || (err == nil && !bot.Active) {
			p.log.DebugContext(ctx, "poll stopped: channel not active")
			return
		}
		if err == nil && !webhookDeleted {
			err = bot.Adapter.DeleteWebhook(ctx, bot.Token, channels.WebhookURL(p.cfg.PublicDomain, lease.ChannelID))
			webhookDeleted = err == nil
		}
		if err == nil {
			lease.Cursor, err = p.fetch(ctx, bot, lease)
		}
		if err != nil && !p.continueAfter(ctx, err) {
			return
		}
	}
}

func (p *Poller) fetch(ctx context.Context, bot channels.Bot, lease pollLease) (string, error) {
	updates, err := bot.Adapter.FetchUpdates(ctx, bot.Token, lease.Cursor, pollWait)
	if err != nil {
		return lease.Cursor, err
	}
	if len(updates.Payloads) == 0 && updates.Cursor == lease.Cursor {
		return lease.Cursor, nil
	}
	if err := p.store(ctx, bot, lease, updates); err != nil {
		return lease.Cursor, err
	}
	return updates.Cursor, nil
}

func (p *Poller) continueAfter(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if errors.Is(err, errLeaseLost) {
		p.log.WarnContext(ctx, errLeaseLost.Error())
		return false
	}
	p.log.WarnContext(ctx, "poll failed", slog.String("exception.message", err.Error()))
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pollRetryWait):
		return true
	}
}
