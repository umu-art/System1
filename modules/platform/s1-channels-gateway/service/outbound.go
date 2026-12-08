package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

// OutboundPrefetch — сколько ответов шлюз держит неподтверждёнными; очередь каждого канала такого же размера, поэтому раздача ответов не блокируется.
const OutboundPrefetch = 100

// maxSendAttempts — сколько раз шлюз пробует отправить ответ при сетевых ошибках и ошибках 5xx Telegram.
const maxSendAttempts = 3

// Consumer читает очередь RabbitMQ.
type Consumer interface {
	Consume(ctx context.Context, queue string, prefetch int, handle func(mq.Delivery)) error
}

// reply — ответ из очереди, который отправит бот канала.
type reply struct {
	id     uuid.UUID
	chatID int64
	text   string
	// fileIDs — файлы ответа, serviceID нужен, чтобы получить их из файлового сервиса.
	fileIDs   []uuid.UUID
	serviceID uuid.UUID
	requestID string
	delivery  mq.Delivery
}

// route передаёт ответ каналу и возвращает false, если канал сейчас не опрашивается.
type route func(channelID uuid.UUID, r reply) bool

// Outbound отправляет ответы из s1.dialogs.outbound через ботов каналов и сообщает сервису диалогов результат.
type Outbound struct {
	q        sqlc.Querier
	tg       Telegram
	dialogs  Dialogs
	files    Files
	consumer Consumer
	log      *slog.Logger
	retry    time.Duration
}

func NewOutbound(q sqlc.Querier, tg Telegram, dialogs Dialogs, files Files, consumer Consumer, log *slog.Logger, retry time.Duration) *Outbound {
	return &Outbound{q: q, tg: tg, dialogs: dialogs, files: files, consumer: consumer, log: log, retry: retry}
}

// consume читает очередь ответов и раздаёт их каналам, пока не отменён ctx, после разрыва подписывается заново.
func (o *Outbound) consume(ctx context.Context, to route) {
	for ctx.Err() == nil {
		err := o.consumer.Consume(ctx, mq.QueueOutbound, OutboundPrefetch, func(d mq.Delivery) {
			o.dispatch(ctx, d, to)
		})
		switch {
		case err == nil || ctx.Err() != nil:
		case errors.Is(err, mq.ErrNotConnected):
			// Разрыв соединения уже записан в лог mq, здесь только ждём переподключения.
			o.log.Debug("consume replies waiting for rabbitmq")
		default:
			o.log.Warn("consume replies failed", slog.String("exception.message", err.Error()))
		}
		sleep(ctx, o.retry)
	}
}

// dispatch передаёт ответ каналу его диалога, а ответ, который отправить некому, отмечает неотправленным.
func (o *Outbound) dispatch(ctx context.Context, d mq.Delivery, to route) {
	var msg mq.OutboundMessage
	if err := json.Unmarshal(d.Body(), &msg); err != nil {
		o.log.Warn("reply skipped: invalid body", slog.String("exception.message", err.Error()))
		ack(o.log, d)
		return
	}
	id, err := uuid.Parse(msg.MessageID)
	if err != nil {
		o.log.Warn("reply skipped: invalid messageId")
		ack(o.log, d)
		return
	}
	// Ответ продолжает X-Request-ID запроса, который его создал.
	requestID := d.RequestID()
	if requestID == "" {
		requestID = uuid.NewString()
	}
	ctx = logx.With(httpx.WithRequestID(ctx, requestID), slog.String("messaging.message.id", id.String()))
	log := o.log.With(
		slog.String("messaging.message.id", id.String()),
		slog.String("http.request.header.x-request-id", requestID),
	)

	dialogID, err := uuid.Parse(msg.DialogID)
	if err != nil {
		o.fail(ctx, log, id, d, "invalid dialogId")
		return
	}
	chat, err := o.q.GetDialogChat(ctx, &dialogID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		o.fail(ctx, log, id, d, "dialog has no chat")
		return
	case err != nil:
		log.Warn("get dialog chat failed", slog.String("exception.message", err.Error()))
		sleep(ctx, o.retry)
		requeue(log, d)
		return
	}
	chatID, err := strconv.ParseInt(chat.ExternalChatID, 10, 64)
	if err != nil {
		o.fail(ctx, log, id, d, "invalid chat id")
		return
	}
	r := reply{id: id, chatID: chatID, text: msg.Text, requestID: requestID, delivery: d}
	if len(msg.FileIDs) > 0 {
		r.fileIDs, err = parseFileIDs(msg.FileIDs)
		if err != nil {
			o.fail(ctx, log, id, d, "invalid fileIds")
			return
		}
		channel, err := o.q.GetChannel(ctx, chat.ChannelID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			o.fail(ctx, log, id, d, "channel not found")
			return
		case err != nil:
			log.Warn("get channel failed", slog.String("exception.message", err.Error()))
			sleep(ctx, o.retry)
			requeue(log, d)
			return
		}
		r.serviceID = channel.ServiceID
	}
	if !to(chat.ChannelID, r) {
		o.fail(ctx, log.With(slog.String("channel.id", chat.ChannelID.String())), id, d, "channel is not polled")
	}
}

// send по порядку отправляет ответы канала, пока не отменён ctx.
func (o *Outbound) send(ctx context.Context, channelID uuid.UUID, token string, replies <-chan reply) {
	log := o.log.With(slog.String("channel.id", channelID.String()))
	ctx = logx.With(ctx, slog.String("channel.id", channelID.String()))
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-replies:
			o.deliver(ctx, log, token, r)
		}
	}
}

// deliver отправляет ответ клиенту и сообщает сервису диалогов, дошёл ли он.
func (o *Outbound) deliver(ctx context.Context, log *slog.Logger, token string, r reply) {
	ctx = logx.With(httpx.WithRequestID(ctx, r.requestID), slog.String("messaging.message.id", r.id.String()))
	log = log.With(
		slog.String("messaging.message.id", r.id.String()),
		slog.String("http.request.header.x-request-id", r.requestID),
	)
	externalID, err := o.sendReply(ctx, log, token, r)
	if ctx.Err() != nil {
		requeue(log, r.delivery)
		return
	}
	req := dialogsapi.MessageDeliveryRequest{
		MessageId:  r.id.String(),
		Result:     dialogsapi.MESSAGEDELIVERYRESULT_SENT,
		ExternalId: strconv.FormatInt(externalID, 10),
	}
	if err != nil {
		log.Warn("reply not sent", slog.String("exception.message", err.Error()))
		req = dialogsapi.MessageDeliveryRequest{MessageId: r.id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_FAILED}
	} else {
		log.DebugContext(ctx, logx.EventReplySent, slog.Int64("telegram.message_id", externalID))
	}
	o.report(ctx, log, r.delivery, req)
}

// withRetry выполняет отправку и повторяет её, если Telegram ограничил частоту, недоступен или ответил 5xx.
func (o *Outbound) withRetry(ctx context.Context, log *slog.Logger, send func() (int64, error)) (int64, error) {
	failures := 0
	for {
		id, err := send()
		if err == nil {
			return id, nil
		}
		if ctx.Err() != nil {
			return 0, err
		}
		wait := o.retry
		var te *telegram.Error
		switch {
		case errors.As(err, &te) && te.Code == http.StatusTooManyRequests:
			if te.RetryAfter > 0 {
				wait = time.Duration(te.RetryAfter) * time.Second
			}
		case errors.As(err, &te) && te.Code < http.StatusInternalServerError:
			return 0, err
		case isAppErr(err):
			return 0, err
		default:
			failures++
			if failures >= maxSendAttempts {
				return 0, err
			}
		}
		log.Warn("send reply failed", slog.String("exception.message", err.Error()))
		if !sleep(ctx, wait) {
			return 0, ctx.Err()
		}
	}
}

// fail сообщает, что ответ не отправлен, потому что отправить его некому.
func (o *Outbound) fail(ctx context.Context, log *slog.Logger, id uuid.UUID, d mq.Delivery, reason string) {
	log.Warn("reply not sent: " + reason)
	o.report(ctx, log, d, dialogsapi.MessageDeliveryRequest{MessageId: id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_FAILED})
}

// report повторяет вызов reportMessageDelivery, пока он не пройдёт, и только потом подтверждает ответ в очереди.
// Ответ не отправляется повторно: при отмене ctx он возвращается в очередь.
func (o *Outbound) report(ctx context.Context, log *slog.Logger, d mq.Delivery, req dialogsapi.MessageDeliveryRequest) {
	for {
		err := o.dialogs.ReportMessageDelivery(ctx, req)
		if err == nil {
			log.DebugContext(ctx, logx.EventDeliveryReported, slog.String("message.delivery.result", string(req.Result)))
			ack(log, d)
			return
		}
		if isAppErr(err) {
			log.Warn("report delivery skipped", slog.String("exception.message", err.Error()))
			ack(log, d)
			return
		}
		if ctx.Err() == nil {
			log.Warn("report delivery failed", slog.String("exception.message", err.Error()))
		}
		if !sleep(ctx, o.retry) {
			requeue(log, d)
			return
		}
	}
}

func isAppErr(err error) bool {
	_, ok := apperr.As(err)
	return ok
}

func ack(log *slog.Logger, d mq.Delivery) {
	if err := d.Ack(); err != nil {
		log.Warn("ack reply failed", slog.String("exception.message", err.Error()))
	}
}

func requeue(log *slog.Logger, d mq.Delivery) {
	if err := d.Requeue(); err != nil {
		log.Warn("requeue reply failed", slog.String("exception.message", err.Error()))
	}
}
