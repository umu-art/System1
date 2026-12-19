package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

const (
	replyPrefetch = 10
	consumeRetry  = 5 * time.Second
	requeueDelay  = time.Second
)

type Consumer interface {
	Consume(ctx context.Context, queue string, prefetch int, handle func(mq.Delivery)) error
}

type Replies struct {
	q        sqlc.Querier
	db       sqlc.DBTX
	outbox   *queue.Outbox
	dialogs  Dialogs
	consumer Consumer
	wake     func()
	log      *slog.Logger
}

func NewReplies(q sqlc.Querier, db sqlc.DBTX, outbox *queue.Outbox, dialogs Dialogs, consumer Consumer, wake func(), log *slog.Logger) *Replies {
	return &Replies{q: q, db: db, outbox: outbox, dialogs: dialogs, consumer: consumer, wake: wake, log: log}
}

func (s *Replies) Run(ctx context.Context) error {
	for {
		err := s.consumer.Consume(ctx, mq.QueueOutbound, replyPrefetch, func(d mq.Delivery) { s.receive(ctx, d) })
		if err != nil && !errors.Is(err, mq.ErrNotConnected) && ctx.Err() == nil {
			s.log.WarnContext(ctx, "consume replies failed", slog.String("exception.message", err.Error()))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(consumeRetry):
		}
	}
}

func (s *Replies) receive(ctx context.Context, d mq.Delivery) {
	requestID := d.RequestID()
	if requestID == "" {
		requestID = uuid.NewString()
	}
	ctx = httpx.WithRequestID(ctx, requestID)
	stored, err := s.store(ctx, d.Body())
	if err != nil {
		s.log.WarnContext(ctx, "reply not stored", slog.String("exception.message", err.Error()))
		select {
		case <-ctx.Done():
		case <-time.After(requeueDelay):
		}
		if err := d.Requeue(); err != nil {
			s.log.WarnContext(ctx, "requeue reply failed", slog.String("exception.message", err.Error()))
		}
		return
	}
	if err := d.Ack(); err != nil {
		s.log.WarnContext(ctx, "ack reply failed", slog.String("exception.message", err.Error()))
	}
	if stored {
		s.wake()
	}
}

func (s *Replies) store(ctx context.Context, body []byte) (bool, error) {
	var msg mq.OutboundMessage
	if err := json.Unmarshal(body, &msg); err != nil {
		s.log.WarnContext(ctx, "reply skipped: invalid body")
		return false, nil
	}
	messageID, err := uuid.Parse(msg.MessageID)
	if err != nil {
		s.log.WarnContext(ctx, "reply skipped: invalid messageId")
		return false, nil
	}
	ctx = logx.With(ctx, slog.String("messaging.message.id", messageID.String()))
	chat, found, err := s.chat(ctx, msg.DialogID)
	if err != nil {
		return false, err
	}
	if !found {
		s.log.WarnContext(ctx, "reply not sent: dialog has no chat")
		return false, reportDelivery(ctx, s.dialogs, s.log, failed(messageID))
	}
	return s.outbox.Insert(ctx, s.db, queue.OutboxItem{
		MessageID:      messageID,
		ChannelID:      chat.ChannelID,
		ExternalChatID: chat.ExternalChatID,
		Payload:        body,
	})
}

func (s *Replies) chat(ctx context.Context, dialogID string) (sqlc.GetDialogChatRow, bool, error) {
	id, err := uuid.Parse(dialogID)
	if err != nil {
		return sqlc.GetDialogChatRow{}, false, nil
	}
	chat, err := s.q.GetDialogChat(ctx, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetDialogChatRow{}, false, nil
	}
	if err != nil {
		return sqlc.GetDialogChatRow{}, false, fmt.Errorf("get dialog chat: %w", err)
	}
	return chat, true, nil
}
