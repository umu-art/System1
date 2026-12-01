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
	ID         *uuid.UUID
	DialogID   uuid.UUID
	ClientID   *uuid.UUID
	Direction  dialogsapi.MessageDirection
	Text       string
	ExternalID *string
	SentAt     *time.Time
}

// Create сохраняет сообщение и публикует его после коммита.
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
	if in.ID != nil {
		err := s.publishOutbound(ctx, msg.ID)
		if err != nil {
			return dialogsapi.MessageDto{}, err
		}
	} else if created {
		if err := s.publish(ctx, msg); err != nil {
			s.log.WarnContext(ctx, "publish message failed",
				slog.String("messaging.message.id", msg.ID.String()),
				slog.String("exception.message", err.Error()),
			)
		}
	}
	return messageDto(msg), nil
}

func (s *Message) publishOutbound(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(q sqlc.Querier) error {
		msg, err := q.LockMessage(ctx, id)
		if err != nil {
			return fmt.Errorf("lock outbound message: %w", err)
		}
		if msg.PublishedAt != nil || deref(msg.DeliveryStatus) != string(dialogsapi.MESSAGEDELIVERYSTATUS_PENDING) {
			return nil
		}
		if err := s.publish(ctx, msg); err != nil {
			return fmt.Errorf("publish outbound message: %w", err)
		}
		if err := q.SetMessagePublished(ctx, id); err != nil {
			return fmt.Errorf("record message publication: %w", err)
		}
		return nil
	})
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
		ID:         in.ID,
		DialogID:   in.DialogID,
		ClientID:   in.ClientID,
		Direction:  string(in.Direction),
		Text:       in.Text,
		ExternalID: in.ExternalID,
		SentAt:     in.SentAt,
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
		params.DeliveryStatus = ptr(string(dialogsapi.MESSAGEDELIVERYSTATUS_PENDING))
	}

	msg, err := q.CreateMessage(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) && in.ID != nil {
		existing, err := q.LockMessage(ctx, *in.ID)
		if err != nil {
			return sqlc.DialogsMessage{}, false, fmt.Errorf("find saved message: %w", err)
		}
		if existing.Direction != params.Direction || existing.DialogID != in.DialogID || existing.Text != in.Text {
			return sqlc.DialogsMessage{}, false, apperr.Conflict("message id already used")
		}
		return existing, false, nil
	}
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("create message: %w", pg.MapErr(err))
	}
	if err := q.TouchDialogLastMessage(ctx, in.DialogID); err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("touch dialog: %w", err)
	}
	return msg, true, nil
}

// Take отдаёт движку входящее сообщение в обработку, сообщение клиента, которому сервис не отвечает, отмечается обработанным.
func (s *Message) Take(ctx context.Context, id uuid.UUID, claimID *uuid.UUID) (dialogsapi.MessageDto, error) {
	var (
		msg     sqlc.DialogsMessage
		skipped bool
	)
	err := s.tx(ctx, func(q sqlc.Querier) error {
		var err error
		msg, skipped, err = s.take(ctx, q, id, claimID)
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
	return messageDto(msg), nil
}

func (s *Message) take(ctx context.Context, q sqlc.Querier, id uuid.UUID, claimID *uuid.UUID) (sqlc.DialogsMessage, bool, error) {
	msg, err := q.LockInboundMessage(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.DialogsMessage{}, false, apperr.NotFound("message not found")
	}
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("lock message: %w", err)
	}
	switch deref(msg.ProcessingStatus) {
	case string(dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING):
	case string(dialogsapi.MESSAGEPROCESSINGSTATUS_PROCESSING):
		if claimID != nil && msg.ClaimID != nil && *msg.ClaimID == *claimID {
			return msg, false, nil
		}
		fallthrough
	default:
		return sqlc.DialogsMessage{}, false, apperr.Conflict("message already taken or processed")
	}

	sender, err := q.GetSenderStatus(ctx, sqlc.GetSenderStatusParams{DialogID: msg.DialogID, ClientID: *msg.ClientID})
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("get sender status: %w", err)
	}
	if sender.Blocked || sender.Restricted || sender.DialogStatus == string(dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT) {
		if err := q.SetMessageProcessed(ctx, msg.ID); err != nil {
			return sqlc.DialogsMessage{}, false, fmt.Errorf("set message processed: %w", err)
		}
		return sqlc.DialogsMessage{}, true, nil
	}

	earlier, err := q.HasEarlierUnprocessedMessage(ctx, msg.ID)
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("check earlier messages: %w", err)
	}
	if earlier {
		return sqlc.DialogsMessage{}, false, apperr.Locked("client has an earlier unprocessed message")
	}

	msg, err = q.SetMessageProcessing(ctx, sqlc.SetMessageProcessingParams{ID: msg.ID, ClaimID: claimID})
	if err != nil {
		return sqlc.DialogsMessage{}, false, fmt.Errorf("set message processing: %w", err)
	}
	return msg, false, nil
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

func (s *Message) publish(ctx context.Context, msg sqlc.DialogsMessage) error {
	var (
		queue string
		body  any
	)
	switch {
	case msg.Direction == string(dialogsapi.MESSAGEDIRECTION_OUTBOUND):
		queue = mq.QueueOutbound
		body = mq.OutboundMessage{MessageID: msg.ID.String(), DialogID: msg.DialogID.String(), Text: msg.Text}
	case deref(msg.ProcessingStatus) == string(dialogsapi.MESSAGEPROCESSINGSTATUS_PENDING):
		queue = mq.QueueInbound
		body = mq.InboundMessage{MessageID: msg.ID.String()}
	default:
		return nil
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	return s.publisher.Publish(ctx, queue, msg.ID.String(), b)
}

func messageDto(row sqlc.DialogsMessage) dialogsapi.MessageDto {
	dto := dialogsapi.MessageDto{
		Id:               row.ID.String(),
		DialogId:         row.DialogID.String(),
		Direction:        dialogsapi.MessageDirection(row.Direction),
		Text:             row.Text,
		ExternalId:       deref(row.ExternalID),
		SentAt:           deref(row.SentAt),
		DeliveryStatus:   dialogsapi.MessageDeliveryStatus(deref(row.DeliveryStatus)),
		ProcessingStatus: dialogsapi.MessageProcessingStatus(deref(row.ProcessingStatus)),
		Created:          row.Created,
	}
	if row.ClientID != nil {
		dto.ClientId = row.ClientID.String()
	}
	return dto
}

func ptr[T any](v T) *T {
	return &v
}
