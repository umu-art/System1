package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/internal/apperr"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

const webhookPath = "/api/channels-gateway/webhook"

type Webhook struct {
	q        sqlc.Querier
	db       sqlc.DBTX
	inbox    *queue.Inbox
	adapters messenger.Adapters
	wake     func()
	log      *slog.Logger
}

func NewWebhook(q sqlc.Querier, db sqlc.DBTX, inbox *queue.Inbox, adapters messenger.Adapters, wake func(), log *slog.Logger) *Webhook {
	return &Webhook{q: q, db: db, inbox: inbox, adapters: adapters, wake: wake, log: log}
}

func (s *Webhook) Receive(ctx context.Context, channelID uuid.UUID, header http.Header, body []byte) error {
	ch, err := s.q.GetWebhookChannel(ctx, channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("channel not found")
	}
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	adapter, err := s.adapters.Find(ch.Platform)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(adapter.SecretFromHeader(header)), []byte(ch.Secret)) != 1 {
		return apperr.Unauthenticated("invalid secret")
	}
	in, err := adapter.Inspect(body)
	if err != nil {
		return apperr.Wrap(apperr.KindInvalid, "invalid update", err)
	}
	if !in.Store {
		s.log.DebugContext(ctx, logx.EventInboundIgnored)
		return nil
	}
	stored, err := s.inbox.Insert(ctx, s.db, queue.InboxItem{
		ChannelID:      channelID,
		ExternalChatID: in.ExternalChatID,
		DedupKey:       in.DedupKey,
		Payload:        body,
	})
	if err != nil {
		return err
	}
	if stored {
		s.log.DebugContext(ctx, logx.EventInboundReceived)
		s.wake()
	}
	return nil
}
