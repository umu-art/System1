package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"system1/platform/s1-channels-gateway/messenger"
)

func (s *Channel) RegisterWebhooks(ctx context.Context, log *slog.Logger) error {
	platforms := s.cfg.ReceiveModes.Platforms(messenger.ReceiveWebhook)
	if len(platforms) == 0 {
		return nil
	}
	rows, err := s.q.ListWebhookChannels(ctx, platforms)
	if err != nil {
		if ctx.Err() == nil {
			log.WarnContext(ctx, "list webhook channels failed", slog.String("exception.message", err.Error()))
		}
		return nil
	}
	for _, row := range rows {
		if err := s.registerWebhook(ctx, row.Platform, row.Token, row.ID, row.Secret); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.WarnContext(ctx, "register webhook failed", slog.String("channel.id", row.ID.String()), slog.String("exception.message", err.Error()))
		}
	}
	log.InfoContext(ctx, "webhooks registered", slog.Int("channels", len(rows)))
	return nil
}

func (s *Channel) registerWebhook(ctx context.Context, platform string, encrypted []byte, id uuid.UUID, sec string) error {
	adapter, err := s.adapters.Find(platform)
	if err != nil {
		return err
	}
	token, err := s.box.Decrypt(encrypted)
	if err != nil {
		return err
	}
	return adapter.SetWebhook(ctx, token, s.webhookURL(id), sec)
}
