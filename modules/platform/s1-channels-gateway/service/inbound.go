package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

// maxLanguageLen — самый длинный язык, который принимает сервис диалогов.
const maxLanguageLen = 10

// Inbound сохраняет в сервисе диалогов сообщения, полученные от платформы.
type Inbound struct {
	q       sqlc.Querier
	dialogs Dialogs
	log     *slog.Logger
}

func NewInbound(q sqlc.Querier, dialogs Dialogs, log *slog.Logger) *Inbound {
	return &Inbound{q: q, dialogs: dialogs, log: log}
}

// Handle сохраняет текстовое сообщение из личного чата и пропускает остальные события.
// Каждый шаг дописывает в связь только недостающее, поэтому повтор после ошибки продолжает с места остановки.
func (s *Inbound) Handle(ctx context.Context, channelID uuid.UUID, u telegram.Update) error {
	s.log.DebugContext(ctx, logx.EventInboundReceived)
	m := u.Message
	if !supported(m) {
		s.ignored(ctx, "unsupported update")
		return nil
	}
	channel, err := s.q.GetChannel(ctx, channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		s.ignored(ctx, "channel not found")
		return nil
	}
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	b, err := s.binding(ctx, channelID, m)
	if err != nil {
		return err
	}
	clientID, err := s.client(ctx, b, m.From)
	if err != nil {
		return err
	}
	ctx = logx.With(ctx, slog.String("client.id", clientID.String()))
	dialogID, err := s.dialog(ctx, b, clientID, channel.ServiceID)
	if err != nil {
		return err
	}
	ctx = logx.With(ctx, slog.String("dialog.id", dialogID.String()))
	err = s.save(ctx, dialogID, clientID, m)
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.KindNotFound {
		return err
	}
	// Владелец удалил диалог: забываем его и заводим клиенту новый.
	if err := s.q.ClearBindingDialog(ctx, sqlc.ClearBindingDialogParams{ID: b.ID, DialogID: dialogID}); err != nil {
		return fmt.Errorf("clear binding dialog: %w", err)
	}
	b.DialogID = nil
	dialogID, err = s.dialog(ctx, b, clientID, channel.ServiceID)
	if err != nil {
		return err
	}
	ctx = logx.With(ctx, slog.String("dialog.id", dialogID.String()))
	return s.save(ctx, dialogID, clientID, m)
}

func (s *Inbound) ignored(ctx context.Context, reason string) {
	s.log.DebugContext(ctx, logx.EventInboundIgnored, slog.String("reason", reason))
}

// binding находит связь пользователя в чате с клиентом и диалогом, при первом сообщении создаёт пустую.
func (s *Inbound) binding(ctx context.Context, channelID uuid.UUID, m *telegram.Message) (sqlc.GetBindingRow, error) {
	chatID := strconv.FormatInt(m.Chat.ID, 10)
	userID := strconv.FormatInt(m.From.ID, 10)
	err := s.q.CreateBinding(ctx, sqlc.CreateBindingParams{ChannelID: channelID, ExternalChatID: chatID, ExternalUserID: userID})
	if err != nil {
		return sqlc.GetBindingRow{}, fmt.Errorf("create binding: %w", err)
	}
	b, err := s.q.GetBinding(ctx, sqlc.GetBindingParams{ChannelID: channelID, ExternalChatID: chatID, ExternalUserID: userID})
	if err != nil {
		return sqlc.GetBindingRow{}, fmt.Errorf("get binding: %w", err)
	}
	return b, nil
}

func (s *Inbound) client(ctx context.Context, b sqlc.GetBindingRow, from *telegram.User) (uuid.UUID, error) {
	if b.ClientID != nil {
		return *b.ClientID, nil
	}
	dto, err := s.dialogs.CreateClient(ctx, dialogsapi.CreateClientRequest{
		DisplayName: displayName(from),
		Language:    language(from.LanguageCode),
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

func (s *Inbound) dialog(ctx context.Context, b sqlc.GetBindingRow, clientID, serviceID uuid.UUID) (uuid.UUID, error) {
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

func (s *Inbound) save(ctx context.Context, dialogID, clientID uuid.UUID, m *telegram.Message) error {
	return s.dialogs.CreateMessage(ctx, dialogsapi.CreateMessageRequest{
		DialogId:   dialogID.String(),
		ClientId:   clientID.String(),
		Direction:  dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:       m.Text,
		ExternalId: strconv.FormatInt(m.MessageID, 10),
		SentAt:     time.Unix(m.Date, 0).UTC(),
	})
}

// supported — сейчас шлюз сохраняет только текстовые сообщения людей в личных чатах.
func supported(m *telegram.Message) bool {
	return m != nil &&
		m.Chat.Type == telegram.ChatPrivate &&
		m.From != nil &&
		!m.From.IsBot &&
		strings.TrimSpace(m.Text) != ""
}

func displayName(u *telegram.User) string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

// language отбрасывает язык, который сервис диалогов не примет из-за длины.
func language(code string) string {
	if utf8.RuneCountInString(code) > maxLanguageLen {
		return ""
	}
	return code
}
