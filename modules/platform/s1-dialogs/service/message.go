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

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/internal/pg"
	"system1/platform/s1-dialogs/store/sqlc"
)

const publishTimeout = 3 * time.Second

type Message struct {
	tx        Tx
	q         sqlc.Querier
	publisher Publisher
	log       *slog.Logger
}

func NewMessage(tx Tx, q sqlc.Querier, publisher Publisher, log *slog.Logger) *Message {
	return &Message{tx: tx, q: q, publisher: publisher, log: log}
}

// MessageInput — проверенные данные нового сообщения.
type MessageInput struct {
	DialogID   uuid.UUID
	ClientID   *uuid.UUID
	Direction  dialogsapi.MessageDirection
	Text       *string
	FileIDs    []uuid.UUID
	Buttons    []dialogsapi.MessageButton
	ExternalID *string
	SentAt     *time.Time
}

// Create сохраняет сообщение и после коммита отправляет его движку или шлюзу, повтор входящего с тем же externalId возвращает уже сохранённое.
func (s *Message) Create(ctx context.Context, in MessageInput) (dialogsapi.MessageDto, error) {
	var (
		msg     sqlc.DialogsMessage
		created bool
	)
	err := s.tx(ctx, func(q sqlc.Querier) error {
		var err error
		msg, created, err = s.create(ctx, q, in)
		return err
	})
	if err != nil {
		return dialogsapi.MessageDto{}, err
	}
	attrs := []slog.Attr{
		slog.String("messaging.message.id", msg.ID.String()),
		slog.String("dialog.id", msg.DialogID.String()),
		slog.String("message.direction", msg.Direction),
		slog.Bool("message.duplicate", !created),
	}
	if msg.ClientID != nil {
		attrs = append(attrs, slog.String("client.id", msg.ClientID.String()))
	}
	s.log.LogAttrs(ctx, slog.LevelDebug, logx.EventMessageCreated, attrs...)
	if created {
		s.publish(ctx, msg)
	}
	return messageDto(msg), nil
}

func (s *Message) create(ctx context.Context, q sqlc.Querier, in MessageInput) (sqlc.DialogsMessage, bool, error) {
	dialog, err := q.LockDialog(ctx, in.DialogID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.DialogsMessage{}, false, apperr.NotFound("dialog not found")
	}
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("lock dialog: %w", err)
	}

	params := sqlc.CreateMessageParams{
		DialogID:   in.DialogID,
		ClientID:   in.ClientID,
		Direction:  string(in.Direction),
		Text:       in.Text,
		FileIds:    in.FileIDs,
		ExternalID: in.ExternalID,
		SentAt:     in.SentAt,
	}
	if len(in.Buttons) != 0 {
		params.Buttons, err = json.Marshal(in.Buttons)
		if err != nil {
			return sqlc.DialogsMessage{}, false, fmt.Errorf("encode buttons: %w", err)
		}
	}
	if in.Direction == dialogsapi.MESSAGEDIRECTION_INBOUND {
		status, err := q.GetParticipantStatus(ctx, sqlc.GetParticipantStatusParams{
			ServiceID: dialog.ServiceID,
			DialogID:  in.DialogID,
			ClientID:  *in.ClientID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.DialogsMessage{}, false, apperr.NotFound("client is not a participant of the dialog")
		}
		if err != nil {
			return sqlc.DialogsMessage{}, false, fmt.Errorf("get participant status: %w", err)
		}
		if in.ExternalID != nil {
			existing, err := q.FindInboundMessage(ctx, sqlc.FindInboundMessageParams{
				DialogID:   in.DialogID,
				ExternalID: in.ExternalID,
			})
			if err == nil {
				return existing, false, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return sqlc.DialogsMessage{}, false, fmt.Errorf("find inbound message: %w", err)
			}
		}
		processing := dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING
		if status.Blocked || status.Restricted || dialog.Status == string(dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT) {
			processing = dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSED
		}
		params.ProcessingStatus = ptr(string(processing))
	} else {
		unserved, err := q.HasUnservedParticipant(ctx, sqlc.HasUnservedParticipantParams{
			ServiceID: dialog.ServiceID,
			DialogID:  in.DialogID,
		})
		if err != nil {
			return sqlc.DialogsMessage{}, false, fmt.Errorf("check participants: %w", err)
		}
		delivery := dialogsapi.MESSAGEDELIVERYSTATUS_PENDING
		if unserved || dialog.Status == string(dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT) {
			delivery = dialogsapi.MESSAGEDELIVERYSTATUS_FAILED
		}
		params.DeliveryStatus = ptr(string(delivery))
	}

	msg, err := q.CreateMessage(ctx, params)
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("create message: %w", pg.MapErr(err))
	}
	if err := q.TouchDialogLastMessage(ctx, in.DialogID); err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("touch dialog: %w", err)
	}
	return msg, true, nil
}

// Take отдаёт движку входящее сообщение в обработку, сообщение клиента, которому сервис не отвечает, отмечается обработанным.
func (s *Message) Take(ctx context.Context, id uuid.UUID) (dialogsapi.MessageDto, error) {
	var (
		msg     dialogsapi.MessageDto
		skipped bool
	)
	err := s.tx(ctx, func(q sqlc.Querier) error {
		var err error
		msg, skipped, err = s.take(ctx, q, id)
		return err
	})
	if err != nil {
		return dialogsapi.MessageDto{}, err
	}
	if skipped {
		s.log.DebugContext(ctx, logx.EventMessageProcessed, slog.String("messaging.message.id", id.String()), slog.String("reason", "client not served"))
		return dialogsapi.MessageDto{}, apperr.Conflict("service does not serve this client")
	}
	s.log.DebugContext(ctx, logx.EventMessageTaken, slog.String("messaging.message.id", id.String()))
	return msg, nil
}

func (s *Message) take(ctx context.Context, q sqlc.Querier, id uuid.UUID) (dialogsapi.MessageDto, bool, error) {
	msg, err := q.LockInboundMessage(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return dialogsapi.MessageDto{}, false, apperr.NotFound("message not found")
	}
	if err != nil {
		return dialogsapi.MessageDto{}, false, fmt.Errorf("lock message: %w", err)
	}
	if deref(msg.ProcessingStatus) != string(dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING) {
		return dialogsapi.MessageDto{}, false, apperr.Conflict("message already taken or processed")
	}

	sender, err := q.GetSenderStatus(ctx, sqlc.GetSenderStatusParams{DialogID: msg.DialogID, ClientID: *msg.ClientID})
	if err != nil {
		return dialogsapi.MessageDto{}, false, fmt.Errorf("get sender status: %w", err)
	}
	if sender.Blocked || sender.Restricted || sender.DialogStatus == string(dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT) {
		if err := q.SetMessageProcessed(ctx, msg.ID); err != nil {
			return dialogsapi.MessageDto{}, false, fmt.Errorf("set message processed: %w", err)
		}
		return dialogsapi.MessageDto{}, true, nil
	}

	earlier, err := q.HasEarlierUnprocessedMessage(ctx, msg.ID)
	if err != nil {
		return dialogsapi.MessageDto{}, false, fmt.Errorf("check earlier messages: %w", err)
	}
	if earlier {
		return dialogsapi.MessageDto{}, false, apperr.Locked("client has an earlier unprocessed message")
	}

	msg, err = q.SetMessageProcessing(ctx, msg.ID)
	if err != nil {
		return dialogsapi.MessageDto{}, false, fmt.Errorf("set message processing: %w", err)
	}
	dto := messageDto(msg)
	dto.ServiceId = sender.ServiceID.String()
	return dto, false, nil
}

// MarkProcessed отмечает входящее сообщение обработанным, повторный вызов ничего не меняет.
func (s *Message) MarkProcessed(ctx context.Context, id uuid.UUID) error {
	n, err := s.q.MarkInboundMessageProcessed(ctx, id)
	if err != nil {
		return fmt.Errorf("mark message processed: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("message not found")
	}
	s.log.DebugContext(ctx, logx.EventMessageProcessed, slog.String("messaging.message.id", id.String()))
	return nil
}

// ReportDelivery сохраняет результат отправки ответа, повторный вызов перезаписывает его.
func (s *Message) ReportDelivery(ctx context.Context, id uuid.UUID, result dialogsapi.MessageDeliveryResult, externalID *string) error {
	n, err := s.q.SetMessageDelivery(ctx, sqlc.SetMessageDeliveryParams{
		ID:             id,
		DeliveryStatus: ptr(string(result)),
		ExternalID:     externalID,
	})
	if err != nil {
		return fmt.Errorf("set message delivery: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("message not found")
	}
	s.log.DebugContext(ctx, logx.EventDeliveryUpdated,
		slog.String("messaging.message.id", id.String()),
		slog.String("message.delivery.result", string(result)),
	)
	return nil
}

// publish отправляет сообщение в очередь, ошибка только пишется в лог: сообщение уже сохранено и уйдёт при повторной отправке.
func (s *Message) publish(ctx context.Context, msg sqlc.DialogsMessage) {
	var (
		queue string
		body  any
	)
	switch {
	case deref(msg.DeliveryStatus) == string(dialogsapi.MESSAGEDELIVERYSTATUS_PENDING):
		queue = mq.QueueOutbound
		out := mq.OutboundMessage{
			MessageID: msg.ID.String(),
			DialogID:  msg.DialogID.String(),
			Text:      deref(msg.Text),
			FileIDs:   fileIDs(msg.FileIds),
		}
		if len(msg.Buttons) != 0 {
			if err := json.Unmarshal(msg.Buttons, &out.Buttons); err != nil {
				s.log.WarnContext(ctx, "publish message failed", slog.String("exception.message", err.Error()))
				return
			}
		}
		body = out
	case deref(msg.ProcessingStatus) == string(dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING):
		queue = mq.QueueInbound
		body = mq.InboundMessage{MessageID: msg.ID.String()}
	default:
		return
	}
	b, err := json.Marshal(body)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
		defer cancel()
		err = s.publisher.Publish(ctx, queue, msg.ID.String(), b)
	}
	if err != nil {
		s.log.WarnContext(ctx, "publish message failed",
			slog.String("messaging.destination.name", queue),
			slog.String("messaging.message.id", msg.ID.String()),
			slog.String("exception.message", err.Error()),
		)
	}
}

// Get возвращает сообщение из неудалённого диалога сервиса.
func (s *Message) Get(ctx context.Context, id, serviceID uuid.UUID) (dialogsapi.MessageDto, error) {
	msg, err := s.q.GetMessage(ctx, sqlc.GetMessageParams{ID: id, ServiceID: serviceID})
	if err != nil {
		return dialogsapi.MessageDto{}, fmt.Errorf("get message: %w", pg.MapErr(err))
	}
	return messageDto(msg), nil
}

// List возвращает страницу сообщений неудалённых диалогов сервиса, новые первыми.
func (s *Message) List(ctx context.Context, serviceID uuid.UUID, dialogID *uuid.UUID, page, size int32) (dialogsapi.MessagePageDto, error) {
	if dialogID != nil {
		if _, err := s.q.GetDialog(ctx, sqlc.GetDialogParams{ID: *dialogID, ServiceID: serviceID}); err != nil {
			return dialogsapi.MessagePageDto{}, fmt.Errorf("get dialog: %w", pg.MapErr(err))
		}
	}
	rows, err := s.q.ListMessages(ctx, sqlc.ListMessagesParams{
		ServiceID: serviceID,
		DialogID:  dialogID,
		Skip:      int64(page) * int64(size),
		Size:      size,
	})
	if err != nil {
		return dialogsapi.MessagePageDto{}, fmt.Errorf("list messages: %w", err)
	}
	total, err := s.q.CountMessages(ctx, sqlc.CountMessagesParams{ServiceID: serviceID, DialogID: dialogID})
	if err != nil {
		return dialogsapi.MessagePageDto{}, fmt.Errorf("count messages: %w", err)
	}
	items := make([]dialogsapi.MessageDto, len(rows))
	for i, row := range rows {
		items[i] = messageDto(row)
	}
	return dialogsapi.MessagePageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func messageDto(row sqlc.DialogsMessage) dialogsapi.MessageDto {
	dto := dialogsapi.MessageDto{
		Id:               row.ID.String(),
		DialogId:         row.DialogID.String(),
		Direction:        dialogsapi.MessageDirection(row.Direction),
		Text:             deref(row.Text),
		ExternalId:       deref(row.ExternalID),
		SentAt:           deref(row.SentAt),
		DeliveryStatus:   dialogsapi.MessageDeliveryStatus(deref(row.DeliveryStatus)),
		ProcessingStatus: dialogsapi.MessageProcessingStatus(deref(row.ProcessingStatus)),
		Created:          row.Created,
	}
	if row.ClientID != nil {
		dto.ClientId = row.ClientID.String()
	}
	dto.FileIds = fileIDs(row.FileIds)
	if len(row.Buttons) != 0 {
		_ = json.Unmarshal(row.Buttons, &dto.Buttons)
	}
	return dto
}

func fileIDs(ids []uuid.UUID) []string {
	var out []string
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func ptr[T any](v T) *T {
	return &v
}
