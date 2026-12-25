package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/internal/mq"
	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

type Outbox struct {
	q       sqlc.Querier
	queue   *queue.Outbox
	opener  *channels.Opener
	dialogs Dialogs
	files   Files
	log     *slog.Logger
}

func NewOutbox(q sqlc.Querier, outbox *queue.Outbox, opener *channels.Opener, dialogs Dialogs, files Files, log *slog.Logger) *Outbox {
	return &Outbox{q: q, queue: outbox, opener: opener, dialogs: dialogs, files: files, log: log}
}

func (s *Outbox) Execute(ctx context.Context, job queue.OutboxJob) (worker.Result, error) {
	ctx = httpx.WithRequestID(ctx, uuid.NewString())
	ctx = logx.With(ctx, slog.String("messaging.message.id", job.Row.MessageID.String()))
	if hasSendResult(job.Row) {
		err := s.finishEarlierAttempt(ctx, job.Row)
		return decideOutbox(job, err), err
	}
	if sendRetry.exhausted(job.Attempts) {
		s.log.WarnContext(ctx, "reply not sent: attempts used up")
		return s.failSend(ctx, job)
	}
	externalID, err := s.send(ctx, job.Row)
	if errors.Is(err, messenger.ErrClientBlockedBot) {
		s.markDialogClientBlocked(ctx, job.Row.DialogID)
	}
	switch {
	case err == nil:
		s.log.DebugContext(ctx, logx.EventReplySent)
		return s.finishSent(ctx, job, externalID)
	case sendInterrupted(ctx, externalID, err), resendable(job.Attempts, externalID, err):
		return decideOutbox(job, err), err
	}
	s.log.WarnContext(ctx, "reply not sent", slog.String("exception.message", err.Error()))
	return s.failSend(ctx, job)
}

func (s *Outbox) markDialogClientBlocked(ctx context.Context, dialogID uuid.UUID) {
	if err := s.dialogs.MarkDialogClientBlocked(ctx, dialogID); err != nil {
		s.log.WarnContext(ctx, "dialog not marked as blocked by client", slog.String("dialog.id", dialogID.String()), slog.String("exception.message", err.Error()))
	}
}

func (s *Outbox) finishEarlierAttempt(ctx context.Context, row sqlc.ClaimOutboxRow) error {
	if row.SentExternalID != nil {
		return s.reportSent(ctx, row.MessageID, *row.SentExternalID)
	}
	return s.reportFailed(ctx, row.MessageID)
}

func (s *Outbox) finishSent(ctx context.Context, job queue.OutboxJob, externalID string) (worker.Result, error) {
	saved, err := s.queue.MarkSent(ctx, job, externalID)
	if errors.Is(err, worker.ErrLeaseLost) {
		return worker.Failed(), err
	}
	if err != nil {
		s.warnNotSaved(ctx, err)
		err := s.reportSent(ctx, job.Row.MessageID, externalID)
		return decideUnsaved(err), err
	}
	err = s.reportSent(ctx, saved.Row.MessageID, externalID)
	return decideOutbox(saved, err), err
}

func (s *Outbox) failSend(ctx context.Context, job queue.OutboxJob) (worker.Result, error) {
	saved, err := s.queue.MarkSendFailed(ctx, job)
	if errors.Is(err, worker.ErrLeaseLost) {
		return worker.Failed(), err
	}
	if err != nil {
		s.warnNotSaved(ctx, err)
		err := s.reportFailed(ctx, job.Row.MessageID)
		return decideUnsaved(err), err
	}
	err = s.reportFailed(ctx, saved.Row.MessageID)
	return decideOutbox(saved, err), err
}

func (s *Outbox) warnNotSaved(ctx context.Context, err error) {
	s.log.WarnContext(ctx, "delivery result not saved", slog.String("exception.message", err.Error()))
}

func sendInterrupted(ctx context.Context, externalID string, err error) bool {
	return errors.Is(ctx.Err(), context.Canceled) && externalID == "" && !errors.Is(err, messenger.ErrMaybeSent)
}

func (s *Outbox) send(ctx context.Context, row sqlc.ClaimOutboxRow) (string, error) {
	chat, err := s.chat(ctx, row.DialogID)
	if err != nil {
		return "", err
	}
	bot, err := s.opener.Open(ctx, chat.ChannelID)
	if errors.Is(err, channels.ErrNotFound) || err == nil && !bot.Active {
		return "", apperr.NotFound("channel not found or disabled")
	}
	if err != nil {
		return "", err
	}
	var msg mq.OutboundMessage
	if err := json.Unmarshal(row.Payload, &msg); err != nil {
		return "", apperr.Wrap(apperr.KindInvalid, "parse reply", err)
	}
	reply, err := s.reply(ctx, bot.ServiceID, msg)
	if err != nil {
		return "", err
	}
	externalID, err := bot.Adapter.SendReply(ctx, bot.Token, chat.ExternalChatID, reply)
	s.opener.DisableIfUnauthorized(ctx, bot, err)
	return externalID, err
}

func (s *Outbox) chat(ctx context.Context, dialogID uuid.UUID) (sqlc.GetDialogChatRow, error) {
	chat, err := s.q.GetDialogChat(ctx, &dialogID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetDialogChatRow{}, apperr.NotFound("dialog has no chat")
	}
	if err != nil {
		return sqlc.GetDialogChatRow{}, fmt.Errorf("get dialog chat: %w", err)
	}
	return chat, nil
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
		f, err := s.findFile(ctx, id, serviceID)
		if err != nil {
			return messenger.Reply{}, err
		}
		var name string
		if f.Name != nil {
			name = *f.Name
		}
		reply.Files = append(reply.Files, messenger.ReplyFile{
			Kind: messenger.Kind(f.Kind),
			Name: name,
			Size: f.Size,
			Open: func(ctx context.Context) (io.ReadCloser, error) {
				return s.files.GetFileContent(ctx, id, serviceID)
			},
		})
	}
	return reply, nil
}

func (s *Outbox) findFile(ctx context.Context, id, serviceID uuid.UUID) (sqlc.GetFileRow, error) {
	f, err := s.q.GetFile(ctx, sqlc.GetFileParams{ID: id, ServiceID: serviceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetFileRow{}, apperr.NotFound("file not found")
	}
	if err != nil {
		return sqlc.GetFileRow{}, fmt.Errorf("get file: %w", err)
	}
	return f, nil
}

func (s *Outbox) reportSent(ctx context.Context, messageID uuid.UUID, externalID string) error {
	return s.report(ctx, dialogsapi.MessageDeliveryRequest{
		MessageId:  messageID.String(),
		Result:     dialogsapi.MESSAGEDELIVERYRESULT_SENT,
		ExternalId: externalID,
	})
}

func (s *Outbox) reportFailed(ctx context.Context, messageID uuid.UUID) error {
	return s.report(ctx, dialogsapi.MessageDeliveryRequest{
		MessageId: messageID.String(),
		Result:    dialogsapi.MESSAGEDELIVERYRESULT_FAILED,
	})
}

func (s *Outbox) report(ctx context.Context, req dialogsapi.MessageDeliveryRequest) error {
	err := s.dialogs.ReportMessageDelivery(ctx, req)
	if _, ok := apperr.As(err); ok {
		s.log.WarnContext(ctx, "delivery report rejected", slog.String("exception.message", err.Error()))
		return nil
	}
	if err != nil {
		return err
	}
	s.log.DebugContext(ctx, logx.EventDeliveryReported, slog.String("message.delivery.result", string(req.Result)))
	return nil
}
