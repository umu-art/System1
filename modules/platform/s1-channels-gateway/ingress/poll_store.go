package ingress

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"system1/platform/internal/logx"
	"system1/platform/internal/pg"
	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
)

func (p *Poller) store(ctx context.Context, bot channels.Bot, lease pollLease, updates messenger.Updates) error {
	items := p.inboxItems(ctx, bot, updates.Payloads)
	stored := 0
	err := pg.InTx(ctx, p.pool, func(tx pgx.Tx) error {
		stored = 0
		for _, item := range items {
			ok, err := p.inbox.Insert(ctx, tx, item)
			if err != nil {
				return err
			}
			if ok {
				stored++
			}
		}
		return lease.saveCursor(ctx, tx, updates.Cursor)
	})
	if err != nil {
		return err
	}
	if stored > 0 {
		p.log.DebugContext(ctx, logx.EventInboundReceived, slog.Int("messaging.batch.message_count", stored))
		p.wake()
	}
	return nil
}

func (p *Poller) inboxItems(ctx context.Context, bot channels.Bot, payloads [][]byte) []queue.InboxItem {
	items := make([]queue.InboxItem, 0, len(payloads))
	for _, payload := range payloads {
		in, err := bot.Adapter.Inspect(payload)
		if err != nil {
			p.log.WarnContext(ctx, "polled update dropped: invalid", slog.String("exception.message", err.Error()))
			continue
		}
		if !in.Store {
			p.log.DebugContext(ctx, logx.EventInboundIgnored)
			continue
		}
		items = append(items, queue.InboxItem{
			ChannelID:      bot.ChannelID,
			ExternalChatID: in.ExternalChatID,
			DedupKey:       in.DedupKey,
			Payload:        payload,
		})
	}
	return items
}
