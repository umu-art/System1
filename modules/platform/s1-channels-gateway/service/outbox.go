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
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const settleTimeout = 10 * time.Second

type Outbox struct {
	q        sqlc.Querier
	adapters messenger.Adapters
	dialogs  Dialogs
	files    Files
	box      *secret.Box
	log      *slog.Logger
}

func NewOutbox(q sqlc.Querier, adapters messenger.Adapters, dialogs Dialogs, files Files, box *secret.Box, log *slog.Logger) *Outbox {
	return &Outbox{q: q, adapters: adapters, dialogs: dialogs, files: files, box: box, log: log}
}

func (s *Outbox) Execute(ctx context.Context, job queue.OutboxJob) (worker.Result, error) {
	row := job.Row
	ctx = httpx.WithRequestID(ctx, uuid.NewString())
	ctx = logx.With(ctx, slog.String("messaging.message.id", row.MessageID.String()))
	switch {
	case row.SentExternalID != nil:
		err := reportDelivery(ctx, s.dialogs, s.log, sent(row.MessageID, *row.SentExternalID))
		return decideOutbox(job.Attempts, err), err
	case row.SendFailed:
		err := reportDelivery(ctx, s.dialogs, s.log, failed(row.MessageID))
		return decideOutbox(job.Attempts, err), err
	case job.Attempts >= outboxAttempts:
		s.log.WarnContext(ctx, "reply not sent: attempts used up")
		return s.giveUp(ctx, row, job.Owner)
	}
	externalID, err := s.send(ctx, row)
	switch {
	case err == nil:
		s.log.DebugContext(ctx, logx.EventReplySent)
		return s.settle(ctx, sent(row.MessageID, externalID), func(ctx context.Context) (int64, error) {
			return s.q.SetOutboxSentExternalID(ctx, sqlc.SetOutboxSentExternalIDParams{ID: row.ID, LockedBy: job.Owner, SentExternalID: &externalID})
		})
	case sendInterrupted(ctx, externalID, err), resendable(job.Attempts, externalID, err):
		return decideOutbox(job.Attempts, err), err
	}
	s.log.WarnContext(ctx, "reply not sent", slog.String("exception.message", err.Error()))
	return s.giveUp(ctx, row, job.Owner)
}

func sendInterrupted(ctx context.Context, externalID string, err error) bool {
	return errors.Is(ctx.Err(), context.Canceled) && externalID == "" && !errors.Is(err, messenger.ErrMaybeSent)
}

func (s *Outbox) giveUp(ctx context.Context, row sqlc.ClaimOutboxRow, owner uuid.UUID) (worker.Result, error) {
	return s.settle(ctx, failed(row.MessageID), func(ctx context.Context) (int64, error) {
		return s.q.SetOutboxSendFailed(ctx, sqlc.SetOutboxSendFailedParams{ID: row.ID, LockedBy: owner})
	})
}

func (s *Outbox) settle(ctx context.Context, req dialogsapi.MessageDeliveryRequest, save func(context.Context) (int64, error)) (worker.Result, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
	defer cancel()
	n, saveErr := save(ctx)
	switch {
	case saveErr != nil:
		s.log.WarnContext(ctx, "delivery result not saved", slog.String("exception.message", saveErr.Error()))
	case n == 0:
		s.log.WarnContext(ctx, "delivery result not saved: lease lost")
		return worker.Done(), nil
	}
	err := reportDelivery(ctx, s.dialogs, s.log, req)
	if err != nil && saveErr != nil {
		err = fmt.Errorf("%w: %w", errResultNotSaved, err)
	}
	// saving the delivery result resets the attempts
	return decideOutbox(0, err), err
}

func (s *Outbox) send(ctx context.Context, row sqlc.ClaimOutboxRow) (string, error) {
	ch, err := s.q.GetOutboxChannel(ctx, row.ChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.NotFound("channel not found or disabled")
	}
	if err != nil {
		return "", fmt.Errorf("get channel: %w", err)
	}
	adapter, err := s.adapters.Find(ch.Platform)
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
	for _, b := range msg.Buttons {
		reply.Buttons = append(reply.Buttons, messenger.Button{Text: b.Text, Command: b.Command, URL: b.URL})
	}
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
