package ingress

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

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

type Subscriber interface {
	Consume(ctx context.Context, queue string, prefetch int, handle func(mq.Delivery)) error
}

type Consumer struct {
	db         sqlc.DBTX
	outbox     *queue.Outbox
	subscriber Subscriber
	wake       func()
	log        *slog.Logger
}

func NewConsumer(db sqlc.DBTX, outbox *queue.Outbox, subscriber Subscriber, wake func(), log *slog.Logger) *Consumer {
	return &Consumer{db: db, outbox: outbox, subscriber: subscriber, wake: wake, log: log}
}

func (s *Consumer) Run(ctx context.Context) error {
	for {
		err := s.subscriber.Consume(ctx, mq.QueueOutbound, replyPrefetch, func(d mq.Delivery) { s.receive(ctx, d) })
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

func (s *Consumer) receive(ctx context.Context, d mq.Delivery) {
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

func (s *Consumer) store(ctx context.Context, body []byte) (bool, error) {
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
	dialogID, err := uuid.Parse(msg.DialogID)
	if err != nil {
		s.log.WarnContext(ctx, "reply skipped: invalid dialogId")
		return false, nil
	}
	return s.outbox.Insert(ctx, s.db, queue.OutboxItem{MessageID: messageID, DialogID: dialogID, Payload: body})
}
