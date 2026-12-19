package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const maxLanguageLen = 10

const fileTooLargeText = "Файл слишком большой. Пожалуйста, отправьте файл меньшего размера или ссылку на него."

type Inbox struct {
	q        sqlc.Querier
	adapters messenger.Adapters
	dialogs  Dialogs
	files    Files
	box      *secret.Box
	log      *slog.Logger
}

func NewInbox(q sqlc.Querier, adapters messenger.Adapters, dialogs Dialogs, files Files, box *secret.Box, log *slog.Logger) *Inbox {
	return &Inbox{q: q, adapters: adapters, dialogs: dialogs, files: files, box: box, log: log}
}

type inboxChat struct {
	channelID uuid.UUID
	serviceID uuid.UUID
	adapter   messenger.Adapter
	token     string
}

func (s *Inbox) Execute(ctx context.Context, job queue.InboxJob) (worker.Result, error) {
	err := s.handle(ctx, job.Row)
	return decideInbox(job.Attempts, err), err
}

func (s *Inbox) handle(ctx context.Context, row sqlc.ClaimInboxRow) error {
	ctx = httpx.WithRequestID(ctx, uuid.NewString())
	ch, err := s.q.GetInboxChannel(ctx, row.ChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.log.WarnContext(ctx, "update skipped: channel removed", slog.String("channel.id", row.ChannelID.String()))
		return nil
	}
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	adapter, err := s.adapters.Find(ch.Platform)
	if err != nil {
		return err
	}
	msg, err := adapter.Parse(row.Payload)
	if err != nil {
		return apperr.Wrap(apperr.KindInvalid, "parse update", err)
	}
	token, err := s.box.Decrypt(ch.Token)
	if err != nil {
		return fmt.Errorf("decrypt token: %w", err)
	}
	chat := inboxChat{channelID: row.ChannelID, serviceID: ch.ServiceID, adapter: adapter, token: token}
	err = s.receive(ctx, chat, msg)
	var me *messenger.Error
	if errors.As(err, &me) && me.Status == http.StatusUnauthorized {
		if err := s.q.DisableChannel(ctx, sqlc.DisableChannelParams{ID: row.ChannelID, Token: ch.Token}); err != nil {
			return fmt.Errorf("disable channel: %w", err)
		}
		s.log.WarnContext(ctx, "channel disabled: invalid token", slog.String("channel.id", row.ChannelID.String()))
	}
	return err
}

func (s *Inbox) receive(ctx context.Context, chat inboxChat, msg messenger.Message) error {
	b, err := s.binding(ctx, chat.channelID, msg)
	if err != nil {
		return err
	}
	clientID, err := s.client(ctx, b, msg)
	if err != nil {
		return err
	}
	ctx = logx.With(ctx, slog.String("client.id", clientID.String()))
	dialogID, err := s.dialog(ctx, b, clientID, chat.serviceID)
	if err != nil {
		return err
	}
	err = s.save(ctx, chat, dialogID, clientID, msg)
	if dialogGone(err) {
		if err := s.q.ClearBindingDialog(ctx, sqlc.ClearBindingDialogParams{ID: b.ID, DialogID: dialogID}); err != nil {
			return fmt.Errorf("clear binding dialog: %w", err)
		}
		b.DialogID = nil
		if dialogID, err = s.dialog(ctx, b, clientID, chat.serviceID); err != nil {
			return err
		}
		err = s.save(ctx, chat, dialogID, clientID, msg)
	}
	if err != nil {
		return err
	}
	if msg.CallbackID != "" {
		if err := chat.adapter.AnswerCallback(ctx, chat.token, msg.CallbackID); err != nil {
			s.log.WarnContext(ctx, "callback not answered", slog.String("exception.message", err.Error()))
		}
	}
	if msg.DroppedFiles > 0 {
		s.reportDropped(ctx, dialogID)
	}
	return nil
}

func dialogGone(err error) bool {
	ae, ok := apperr.As(err)
	return ok && (ae.Kind == apperr.KindNotFound || ae.Kind == apperr.KindUnprocessable)
}

func (s *Inbox) binding(ctx context.Context, channelID uuid.UUID, msg messenger.Message) (sqlc.GetBindingRow, error) {
	err := s.q.CreateBinding(ctx, sqlc.CreateBindingParams{ChannelID: channelID, ExternalChatID: msg.ExternalChatID, ExternalUserID: msg.ExternalUserID})
	if err != nil {
		return sqlc.GetBindingRow{}, fmt.Errorf("create binding: %w", err)
	}
	b, err := s.q.GetBinding(ctx, sqlc.GetBindingParams{ChannelID: channelID, ExternalChatID: msg.ExternalChatID, ExternalUserID: msg.ExternalUserID})
	if err != nil {
		return sqlc.GetBindingRow{}, fmt.Errorf("get binding: %w", err)
	}
	return b, nil
}

func (s *Inbox) client(ctx context.Context, b sqlc.GetBindingRow, msg messenger.Message) (uuid.UUID, error) {
	if b.ClientID != nil {
		return *b.ClientID, nil
	}
	dto, err := s.dialogs.CreateClient(ctx, dialogsapi.CreateClientRequest{
		DisplayName: msg.DisplayName,
		Language:    language(msg.Language),
	})
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.Parse(dto.Id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("create client: parse id: %w", err)
	}
	if err := s.q.SetBindingClient(ctx, sqlc.SetBindingClientParams{ID: b.ID, ClientID: id}); err != nil {
		return uuid.Nil, fmt.Errorf("set binding client: %w", err)
	}
	return id, nil
}

func (s *Inbox) dialog(ctx context.Context, b sqlc.GetBindingRow, clientID, serviceID uuid.UUID) (uuid.UUID, error) {
	if b.DialogID != nil {
		return *b.DialogID, nil
	}
	dto, err := s.dialogs.CreateDialog(ctx, dialogsapi.CreateDialogRequest{
		ClientId:  clientID.String(),
		ServiceId: serviceID.String(),
		Type:      dialogsapi.DIALOGTYPE_PRIVATE,
	})
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.Parse(dto.Id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("create dialog: parse id: %w", err)
	}
	if err := s.q.SetBindingDialog(ctx, sqlc.SetBindingDialogParams{ID: b.ID, DialogID: id}); err != nil {
		return uuid.Nil, fmt.Errorf("set binding dialog: %w", err)
	}
	return id, nil
}

func (s *Inbox) save(ctx context.Context, chat inboxChat, dialogID, clientID uuid.UUID, msg messenger.Message) error {
	if msg.Text == "" && len(msg.Files) == 0 {
		return nil
	}
	ctx = logx.With(ctx, slog.String("dialog.id", dialogID.String()))
	fileIDs := make([]string, 0, len(msg.Files))
	for _, f := range msg.Files {
		id, err := s.importFile(ctx, chat, dialogID, f)
		if err != nil {
			return err
		}
		fileIDs = append(fileIDs, id)
	}
	return s.dialogs.CreateMessage(ctx, dialogsapi.CreateMessageRequest{
		DialogId:   dialogID.String(),
		ClientId:   clientID.String(),
		Direction:  dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:       msg.Text,
		FileIds:    fileIDs,
		ExternalId: msg.ExternalMessageID,
		SentAt:     msg.SentAt,
	})
}

func (s *Inbox) importFile(ctx context.Context, chat inboxChat, dialogID uuid.UUID, f messenger.File) (string, error) {
	url, err := chat.adapter.DownloadURL(ctx, chat.token, f.Ref)
	if err != nil {
		return "", err
	}
	dto, err := s.files.ImportFile(ctx, filesapi.ImportFileRequest{
		ServiceId: chat.serviceID.String(),
		DialogId:  dialogID.String(),
		Source:    filesapi.FileSource{Url: url},
		Kind:      filesapi.FileKind(f.Kind),
		Name:      f.Name,
	})
	if err != nil {
		return "", err
	}
	return dto.Id, nil
}

func (s *Inbox) reportDropped(ctx context.Context, dialogID uuid.UUID) {
	err := s.dialogs.CreateMessage(ctx, dialogsapi.CreateMessageRequest{
		DialogId:  dialogID.String(),
		Direction: dialogsapi.MESSAGEDIRECTION_OUTBOUND,
		Text:      fileTooLargeText,
	})
	if err != nil {
		s.log.WarnContext(ctx, "file too large reply not saved", slog.String("exception.message", err.Error()))
	}
}

func language(code string) string {
	if utf8.RuneCountInString(code) > maxLanguageLen {
		return ""
	}
	return code
}
