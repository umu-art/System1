package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

// removeBatch — сколько диалогов удаляется одним вызовом сервиса диалогов.
const removeBatch = 1000

type Channel struct {
	q       sqlc.Querier
	tg      Telegram
	dialogs Dialogs
	box     *secret.Box
}

func NewChannel(q sqlc.Querier, tg Telegram, dialogs Dialogs, box *secret.Box) *Channel {
	return &Channel{q: q, tg: tg, dialogs: dialogs, box: box}
}

// Delete сначала удаляет диалоги канала, потом сам канал с токеном, чтобы после ошибки повторный вызов доделал удаление.
func (s *Channel) Delete(ctx context.Context, id uuid.UUID) error {
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	ids, err := s.q.ListChannelDialogIDs(ctx, id)
	if err != nil {
		return fmt.Errorf("list channel dialogs: %w", err)
	}
	for batch := range slices.Chunk(ids, removeBatch) {
		if err := s.dialogs.RemoveDialogs(ctx, batch); err != nil {
			return err
		}
	}
	n, err := s.q.RemoveChannel(ctx, id)
	if err != nil {
		return fmt.Errorf("remove channel: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("channel not found")
	}
	return nil
}

// Create подключает бота к сервису: проверяет токен, отключает webhook и сохраняет канал с зашифрованным токеном.
func (s *Channel) Create(ctx context.Context, serviceID uuid.UUID, platform gatewayapi.ChannelPlatform, token string) (gatewayapi.ChannelDto, error) {
	if platform != gatewayapi.CHANNELPLATFORM_TELEGRAM {
		return gatewayapi.ChannelDto{}, apperr.NotImplemented()
	}
	exists, err := s.q.ServiceExists(ctx, serviceID)
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("check service: %w", err)
	}
	if !exists {
		return gatewayapi.ChannelDto{}, apperr.NotFound("service not found")
	}
	bot, err := s.tg.GetMe(ctx, token)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	botID := strconv.FormatInt(bot.ID, 10)
	connected, err := s.q.BotConnected(ctx, sqlc.BotConnectedParams{Platform: string(platform), ExternalBotID: botID})
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("check bot: %w", err)
	}
	if connected {
		return gatewayapi.ChannelDto{}, apperr.Conflict("bot already connected")
	}
	if err := s.tg.DeleteWebhook(ctx, token); err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	encrypted, err := s.box.Encrypt(token)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	row, err := s.q.CreateChannel(ctx, sqlc.CreateChannelParams{
		ServiceID:     serviceID,
		Platform:      string(platform),
		Token:         encrypted,
		ExternalBotID: botID,
		BotUsername:   bot.Username,
	})
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("create channel: %w", pg.MapErr(err))
	}
	return channelDto(sqlc.GetChannelRow(row)), nil
}

// UpdateToken заменяет токен бота канала новым токеном того же бота.
func (s *Channel) UpdateToken(ctx context.Context, id uuid.UUID, token string) (gatewayapi.ChannelDto, error) {
	channel, err := s.q.GetChannel(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return gatewayapi.ChannelDto{}, apperr.NotFound("channel not found")
	}
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("get channel: %w", err)
	}
	bot, err := s.tg.GetMe(ctx, token)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	if strconv.FormatInt(bot.ID, 10) != channel.ExternalBotID {
		return gatewayapi.ChannelDto{}, apperr.Invalid("token belongs to another bot")
	}
	encrypted, err := s.box.Encrypt(token)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	row, err := s.q.UpdateChannelToken(ctx, sqlc.UpdateChannelTokenParams{
		ID:          id,
		Token:       encrypted,
		BotUsername: bot.Username,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return gatewayapi.ChannelDto{}, apperr.NotFound("channel not found")
	}
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("update channel token: %w", err)
	}
	return channelDto(sqlc.GetChannelRow(row)), nil
}

// Get возвращает неудалённый канал.
func (s *Channel) Get(ctx context.Context, id uuid.UUID) (gatewayapi.ChannelDto, error) {
	row, err := s.q.GetChannel(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return gatewayapi.ChannelDto{}, apperr.NotFound("channel not found")
	}
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("get channel: %w", err)
	}
	return channelDto(row), nil
}

// List возвращает страницу неудалённых каналов сервиса, новые первыми, status == nil означает без фильтра.
func (s *Channel) List(ctx context.Context, serviceID uuid.UUID, status *gatewayapi.ChannelStatus, page, size int32) (gatewayapi.ChannelPageDto, error) {
	var st *string
	if status != nil {
		v := string(*status)
		st = &v
	}
	rows, err := s.q.ListChannels(ctx, sqlc.ListChannelsParams{
		ServiceID: serviceID,
		Status:    st,
		Skip:      int64(page) * int64(size),
		Size:      size,
	})
	if err != nil {
		return gatewayapi.ChannelPageDto{}, fmt.Errorf("list channels: %w", err)
	}
	total, err := s.q.CountChannels(ctx, sqlc.CountChannelsParams{ServiceID: serviceID, Status: st})
	if err != nil {
		return gatewayapi.ChannelPageDto{}, fmt.Errorf("count channels: %w", err)
	}
	items := make([]gatewayapi.ChannelDto, len(rows))
	for i, row := range rows {
		items[i] = channelDto(sqlc.GetChannelRow(row))
	}
	return gatewayapi.ChannelPageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func channelDto(row sqlc.GetChannelRow) gatewayapi.ChannelDto {
	return gatewayapi.ChannelDto{
		Id:          row.ID.String(),
		ServiceId:   row.ServiceID.String(),
		Platform:    gatewayapi.ChannelPlatform(row.Platform),
		BotUsername: row.BotUsername,
		Status:      gatewayapi.ChannelStatus(row.Status),
		Created:     row.Created,
	}
}
