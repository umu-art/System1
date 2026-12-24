package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

const (
	removeBatch = 1000
	secretBytes = 32
)

type ChannelConfig struct {
	PublicDomain string
	ReceiveModes messenger.ReceiveModes
}

type Channel struct {
	q        sqlc.Querier
	adapters messenger.Adapters
	dialogs  Dialogs
	box      *secret.Box
	cfg      ChannelConfig
}

func NewChannel(q sqlc.Querier, adapters messenger.Adapters, dialogs Dialogs, box *secret.Box, cfg ChannelConfig) (*Channel, error) {
	if cfg.PublicDomain == "" {
		return nil, errors.New("channel config: public domain is empty")
	}
	for platform := range adapters {
		if _, ok := cfg.ReceiveModes[platform]; !ok {
			return nil, fmt.Errorf("channel config: no receive mode for platform %s", platform)
		}
	}
	return &Channel{q: q, adapters: adapters, dialogs: dialogs, box: box, cfg: cfg}, nil
}

func (s *Channel) Create(ctx context.Context, userID, serviceID uuid.UUID, platform gatewayapi.ChannelPlatform, token string) (gatewayapi.ChannelDto, error) {
	adapter, err := s.adapter(string(platform))
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	if err := s.checkServiceOwned(ctx, userID, serviceID); err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	bot, err := adapter.GetBot(ctx, token)
	if err != nil {
		return gatewayapi.ChannelDto{}, platformErr(err)
	}
	connected, err := s.q.BotConnected(ctx, sqlc.BotConnectedParams{Platform: string(platform), ExternalBotID: bot.ExternalID})
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("check bot: %w", err)
	}
	if connected {
		return gatewayapi.ChannelDto{}, apperr.Conflict("bot already connected")
	}
	encrypted, err := s.box.Encrypt(token)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	sec, err := newSecret()
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	row, err := s.q.CreateChannel(ctx, sqlc.CreateChannelParams{
		ServiceID:     serviceID,
		Platform:      string(platform),
		Token:         encrypted,
		Secret:        sec,
		ExternalBotID: bot.ExternalID,
		BotUsername:   bot.Username,
	})
	if err != nil {
		return gatewayapi.ChannelDto{}, fmt.Errorf("create channel: %w", pg.MapErr(err))
	}
	if err := s.setWebhook(ctx, adapter, string(platform), token, row.ID, sec); err != nil {
		if _, rerr := s.q.RemoveChannel(context.WithoutCancel(ctx), row.ID); rerr != nil {
			return gatewayapi.ChannelDto{}, errors.Join(platformErr(err), fmt.Errorf("remove channel: %w", rerr))
		}
		return gatewayapi.ChannelDto{}, platformErr(err)
	}
	return channelDto(sqlc.GetChannelRow(row)), nil
}

func (s *Channel) UpdateToken(ctx context.Context, userID, id uuid.UUID, token string) (gatewayapi.ChannelDto, error) {
	ch, err := s.q.GetOwnedChannelBot(ctx, sqlc.GetOwnedChannelBotParams{ID: id, UserID: userID})
	if err != nil {
		return gatewayapi.ChannelDto{}, channelErr(err)
	}
	adapter, err := s.adapter(ch.Platform)
	if err != nil {
		return gatewayapi.ChannelDto{}, err
	}
	bot, err := adapter.GetBot(ctx, token)
	if err != nil {
		return gatewayapi.ChannelDto{}, platformErr(err)
	}
	if bot.ExternalID != ch.ExternalBotID {
		return gatewayapi.ChannelDto{}, apperr.Unprocessable("token belongs to another bot")
	}
	if err := s.setWebhook(ctx, adapter, ch.Platform, token, id, ch.Secret); err != nil {
		return gatewayapi.ChannelDto{}, platformErr(err)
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

func (s *Channel) Delete(ctx context.Context, userID, id uuid.UUID) error {
	ch, err := s.q.GetOwnedChannelBot(ctx, sqlc.GetOwnedChannelBotParams{ID: id, UserID: userID})
	if err != nil {
		return channelErr(err)
	}
	return s.remove(ctx, id, ch.Platform, ch.Token)
}

func (s *Channel) remove(ctx context.Context, id uuid.UUID, platform string, encrypted []byte) error {
	adapter, err := s.adapter(platform)
	if err != nil {
		return err
	}
	token, err := s.box.Decrypt(encrypted)
	if err != nil {
		return err
	}
	if err := adapter.DeleteWebhook(ctx, token, s.webhookURL(id)); err != nil && !hasStatus(err, http.StatusUnauthorized) {
		return platformErr(err)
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

// Get возвращает неудалённый канал.
func (s *Channel) Get(ctx context.Context, userID, id uuid.UUID) (gatewayapi.ChannelDto, error) {
	row, err := s.q.GetChannel(ctx, sqlc.GetChannelParams{ID: id, UserID: userID})
	if err != nil {
		return gatewayapi.ChannelDto{}, channelErr(err)
	}
	return channelDto(row), nil
}

// List возвращает страницу неудалённых каналов сервиса, новые первыми, status == nil означает без фильтра.
func (s *Channel) List(ctx context.Context, userID, serviceID uuid.UUID, status *gatewayapi.ChannelStatus, page, size int32) (gatewayapi.ChannelPageDto, error) {
	if err := s.checkServiceOwned(ctx, userID, serviceID); err != nil {
		return gatewayapi.ChannelPageDto{}, err
	}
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

func (s *Channel) checkServiceOwned(ctx context.Context, userID, serviceID uuid.UUID) error {
	owned, err := s.q.ServiceOwned(ctx, sqlc.ServiceOwnedParams{ID: serviceID, UserID: userID})
	if err != nil {
		return fmt.Errorf("check service: %w", err)
	}
	if !owned {
		return apperr.NotFound("service not found")
	}
	return nil
}

func (s *Channel) adapter(platform string) (messenger.Adapter, error) {
	adapter, err := s.adapters.Find(platform)
	if err != nil {
		return nil, apperr.NotImplemented()
	}
	return adapter, nil
}

func (s *Channel) setWebhook(ctx context.Context, adapter messenger.Adapter, platform, token string, id uuid.UUID, sec string) error {
	if s.cfg.ReceiveModes[platform] == messenger.ReceivePolling {
		return nil
	}
	return adapter.SetWebhook(ctx, token, s.webhookURL(id), sec)
}

func (s *Channel) webhookURL(id uuid.UUID) string {
	return channels.WebhookURL(s.cfg.PublicDomain, id)
}

func newSecret() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func channelErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("channel not found")
	}
	return fmt.Errorf("get channel: %w", err)
}

func platformErr(err error) error {
	if hasStatus(err, http.StatusUnauthorized) || hasStatus(err, http.StatusNotFound) {
		return apperr.Unprocessable("invalid token")
	}
	return apperr.BadGateway("platform request failed", err)
}

func hasStatus(err error, status int) bool {
	var me *messenger.Error
	return errors.As(err, &me) && me.Status == status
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
