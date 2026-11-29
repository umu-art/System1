package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type Channel struct {
	q sqlc.Querier
}

func NewChannel(q sqlc.Querier) *Channel {
	return &Channel{q: q}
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
