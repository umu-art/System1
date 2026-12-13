package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

type Outbox struct {
	q        sqlc.Querier
	adapters Adapters
	dialogs  Dialogs
	files    Files
	box      *secret.Box
	log      *slog.Logger
}

func NewOutbox(q sqlc.Querier, adapters Adapters, dialogs Dialogs, files Files, box *secret.Box, log *slog.Logger) *Outbox {
	return &Outbox{q: q, adapters: adapters, dialogs: dialogs, files: files, box: box, log: log}
}

func (s *Outbox) Execute(ctx context.Context, job OutboxJob) error {
	return stopPermanent(s.handle(ctx, job.Row))
}

func (s *Outbox) handle(ctx context.Context, row sqlc.ClaimOutboxRow) error {
	ctx = httpx.WithRequestID(ctx, uuid.NewString())
	ctx = logx.With(ctx, slog.String("messaging.message.id", row.MessageID.String()))
	if row.SentExternalID != nil {
		return reportDelivery(ctx, s.dialogs, s.log, sent(row.MessageID, *row.SentExternalID))
	}
	if row.SendFailed {
		return reportDelivery(ctx, s.dialogs, s.log, failed(row.MessageID))
	}
	if row.Reclaimed {
		s.log.WarnContext(ctx, "reply not sent: previous attempt was interrupted")
		return s.giveUp(ctx, row)
	}
	if row.Attempts == 0 && time.Since(row.Created) > firstSendDeadline {
		s.log.WarnContext(ctx, "reply not sent: deadline passed")
		return s.giveUp(ctx, row)
	}
	externalID, err := s.send(ctx, row)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		if delay, ok := sendDelay(row, err); ok && externalID == "" {
			return worker.RetryAfter(err, delay)
		}
		s.log.WarnContext(ctx, "reply not sent", slog.String("exception.message", err.Error()))
		return s.giveUp(ctx, row)
	}
	if err := s.q.SetOutboxSentExternalID(ctx, sqlc.SetOutboxSentExternalIDParams{ID: row.ID, SentExternalID: &externalID}); err != nil {
		s.log.WarnContext(ctx, "sent external id not saved", slog.String("exception.message", err.Error()))
	}
	s.log.DebugContext(ctx, logx.EventReplySent)
	if err := reportDelivery(ctx, s.dialogs, s.log, sent(row.MessageID, externalID)); err != nil {
		return worker.RetryAfter(err, reportRetryDelay)
	}
	return nil
}

func (s *Outbox) giveUp(ctx context.Context, row sqlc.ClaimOutboxRow) error {
	if err := s.q.SetOutboxSendFailed(ctx, row.ID); err != nil {
		s.log.WarnContext(ctx, "send failure not saved", slog.String("exception.message", err.Error()))
	}
	return reportDelivery(ctx, s.dialogs, s.log, failed(row.MessageID))
}

func (s *Outbox) send(ctx context.Context, row sqlc.ClaimOutboxRow) (string, error) {
	ch, err := s.q.GetOutboxChannel(ctx, row.ChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.NotFound("channel not found or disabled")
	}
	if err != nil {
		return "", fmt.Errorf("get channel: %w", err)
	}
	adapter, err := s.adapters.get(ch.Platform)
	if err != nil {
		return "", err
	}
	var msg mq.OutboundMessage
	if err := json.Unmarshal(row.Payload, &msg); err != nil {
		return "", apperr.Wrap(apperr.KindInvalid, "parse reply", err)
	}
	reply, err := s.reply(ctx, ch.ServiceID, msg)
	if err != nil {
		return "", err
	}
	token, err := s.box.Decrypt(ch.Token)
	if err != nil {
		return "", fmt.Errorf("decrypt token: %w", err)
	}
	externalID, err := adapter.SendReply(ctx, token, row.ExternalChatID, reply)
	var me *messenger.Error
	if errors.As(err, &me) && me.Status == http.StatusUnauthorized {
		if err := s.q.DisableChannel(ctx, sqlc.DisableChannelParams{ID: row.ChannelID, Token: ch.Token}); err != nil {
			return "", fmt.Errorf("disable channel: %w", err)
		}
		s.log.WarnContext(ctx, "channel disabled: invalid token", slog.String("channel.id", row.ChannelID.String()))
	}
	return externalID, err
}

func (s *Outbox) reply(ctx context.Context, serviceID uuid.UUID, msg mq.OutboundMessage) (messenger.Reply, error) {
	reply := messenger.Reply{Text: msg.Text}
	for _, v := range msg.FileIDs {
		id, err := uuid.Parse(v)
		if err != nil {
			return messenger.Reply{}, apperr.Invalid("invalid file id")
		}
		f, err := s.files.GetFile(ctx, id, serviceID)
		if err != nil {
			return messenger.Reply{}, err
		}
		reply.Files = append(reply.Files, messenger.ReplyFile{
			Kind: messenger.Kind(f.Kind),
			Name: f.Name,
			Size: f.Size,
			Open: func(ctx context.Context) (io.ReadCloser, error) {
				return s.files.GetFileContent(ctx, id, serviceID)
			},
		})
	}
	return reply, nil
}

func sent(messageID uuid.UUID, externalID string) dialogsapi.MessageDeliveryRequest {
	return dialogsapi.MessageDeliveryRequest{
		MessageId:  messageID.String(),
		Result:     dialogsapi.MESSAGEDELIVERYRESULT_SENT,
		ExternalId: externalID,
	}
}

func failed(messageID uuid.UUID) dialogsapi.MessageDeliveryRequest {
	return dialogsapi.MessageDeliveryRequest{
		MessageId: messageID.String(),
		Result:    dialogsapi.MESSAGEDELIVERYRESULT_FAILED,
	}
}

func reportDelivery(ctx context.Context, dialogs Dialogs, log *slog.Logger, req dialogsapi.MessageDeliveryRequest) error {
	err := dialogs.ReportMessageDelivery(ctx, req)
	if _, ok := apperr.As(err); ok {
		log.WarnContext(ctx, "delivery report rejected", slog.String("exception.message", err.Error()))
		return nil
	}
	if err != nil {
		return err
	}
	log.DebugContext(ctx, logx.EventDeliveryReported, slog.String("message.delivery.result", string(req.Result)))
	return nil
}
