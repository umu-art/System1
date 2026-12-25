package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const maxLanguageLen = 10

const fileTooLargeText = "Файл слишком большой. Пожалуйста, отправьте файл меньшего размера или ссылку на него."

type Inbox struct {
	q       sqlc.Querier
	opener  *channels.Opener
	dialogs Dialogs
	files   Files
	log     *slog.Logger
}

func NewInbox(q sqlc.Querier, opener *channels.Opener, dialogs Dialogs, files Files, log *slog.Logger) *Inbox {
	return &Inbox{q: q, opener: opener, dialogs: dialogs, files: files, log: log}
}

func (s *Inbox) Execute(ctx context.Context, job queue.InboxJob) (worker.Result, error) {
	err := s.handle(ctx, job.Row)
	return decideInbox(job.Attempts, err), err
}

func (s *Inbox) handle(ctx context.Context, row sqlc.ClaimInboxRow) error {
	ctx = httpx.WithRequestID(ctx, uuid.NewString())
	bot, err := s.opener.Open(ctx, row.ChannelID)
	if errors.Is(err, channels.ErrNotFound) {
		s.log.WarnContext(ctx, "update skipped: channel removed", slog.String("channel.id", row.ChannelID.String()))
		return nil
	}
	if err != nil {
		return err
	}
	event, err := bot.Adapter.Parse(row.Payload)
	if err != nil {
		return apperr.Wrap(apperr.KindInvalid, "parse update", err)
	}
	switch event.Kind {
	case messenger.EventMessage:
		err = s.receive(ctx, bot, event)
		s.opener.DisableIfUnauthorized(ctx, bot, err)
		return err
	case messenger.EventClientBlocked:
		return s.markExistingDialog(ctx, bot.ChannelID, event, s.dialogs.MarkDialogClientBlocked)
	case messenger.EventClientUnblocked:
		return s.markExistingDialog(ctx, bot.ChannelID, event, s.dialogs.MarkDialogClientUnblocked)
	default:
		return apperr.Invalid(fmt.Sprintf("unknown event kind %q", event.Kind))
	}
}

func (s *Inbox) markExistingDialog(ctx context.Context, channelID uuid.UUID, event messenger.Event, mark func(context.Context, uuid.UUID) error) error {
	b, err := s.q.GetBinding(ctx, sqlc.GetBindingParams{ChannelID: channelID, ExternalChatID: event.ExternalChatID, ExternalUserID: event.ExternalUserID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && b.DialogID == nil {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get binding: %w", err)
	}
	ctx = logx.With(ctx, slog.String("dialog.id", b.DialogID.String()))
	err = mark(ctx, *b.DialogID)
	if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindUnprocessable {
		s.log.WarnContext(ctx, "update skipped: dialog removed", slog.String("exception.message", err.Error()))
		return nil
	}
	return err
}

func (s *Inbox) receive(ctx context.Context, bot channels.Bot, event messenger.Event) error {
	msg := event.Message
	b, err := s.binding(ctx, bot.ChannelID, event)
	if err != nil {
		return err
	}
	clientID, err := s.client(ctx, b, msg)
	if err != nil {
		return err
	}
	ctx = logx.With(ctx, slog.String("client.id", clientID.String()))
	if b.ClientID != nil {
		if err := s.updateClientProfileIfChanged(ctx, clientID, msg); err != nil {
			s.log.WarnContext(ctx, "client profile not updated", slog.String("exception.message", err.Error()))
		}
	}
	dialogID, err := s.dialog(ctx, b, clientID, bot.ServiceID)
	if err != nil {
		return err
	}
	err = s.unblockDialogAndSaveMessage(ctx, bot, dialogID, clientID, msg)
	if dialogGone(err) {
		if err := s.q.ClearBindingDialog(ctx, sqlc.ClearBindingDialogParams{ID: b.ID, DialogID: dialogID}); err != nil {
			return fmt.Errorf("clear binding dialog: %w", err)
		}
		b.DialogID = nil
		if dialogID, err = s.dialog(ctx, b, clientID, bot.ServiceID); err != nil {
			return err
		}
		err = s.unblockDialogAndSaveMessage(ctx, bot, dialogID, clientID, msg)
	}
	if err != nil {
		return err
	}
	if msg.CallbackID != "" {
		if err := bot.Adapter.AnswerCallback(ctx, bot.Token, msg.CallbackID); err != nil {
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

func (s *Inbox) binding(ctx context.Context, channelID uuid.UUID, event messenger.Event) (sqlc.GetBindingRow, error) {
	err := s.q.CreateBinding(ctx, sqlc.CreateBindingParams{ChannelID: channelID, ExternalChatID: event.ExternalChatID, ExternalUserID: event.ExternalUserID})
	if err != nil {
		return sqlc.GetBindingRow{}, fmt.Errorf("create binding: %w", err)
	}
	b, err := s.q.GetBinding(ctx, sqlc.GetBindingParams{ChannelID: channelID, ExternalChatID: event.ExternalChatID, ExternalUserID: event.ExternalUserID})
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

func (s *Inbox) unblockDialogAndSaveMessage(ctx context.Context, bot channels.Bot, dialogID, clientID uuid.UUID, msg messenger.Message) error {
	if err := s.unblockDialogIfClientBlockedBot(ctx, dialogID); err != nil {
		return err
	}
	return s.save(ctx, bot, dialogID, clientID, msg)
}

func (s *Inbox) unblockDialogIfClientBlockedBot(ctx context.Context, dialogID uuid.UUID) error {
	blocked, err := s.q.IsClientBlockedBot(ctx, dialogID)
	if err != nil {
		return fmt.Errorf("check client blocked bot: %w", err)
	}
	if !blocked {
		return nil
	}
	return s.dialogs.MarkDialogClientUnblocked(ctx, dialogID)
}

func (s *Inbox) save(ctx context.Context, bot channels.Bot, dialogID, clientID uuid.UUID, msg messenger.Message) error {
	if msg.Text == "" && len(msg.Files) == 0 {
		return nil
	}
	ctx = logx.With(ctx, slog.String("dialog.id", dialogID.String()))
	fileIDs := make([]string, 0, len(msg.Files))
	for _, f := range msg.Files {
		id, err := s.importFile(ctx, bot, dialogID, f)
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

func (s *Inbox) importFile(ctx context.Context, bot channels.Bot, dialogID uuid.UUID, f messenger.File) (string, error) {
	url, err := bot.Adapter.DownloadURL(ctx, bot.Token, f.Ref)
	if err != nil {
		return "", err
	}
	dto, err := s.files.ImportFile(ctx, filesapi.ImportFileRequest{
		ServiceId: bot.ServiceID.String(),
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
