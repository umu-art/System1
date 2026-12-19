package channels

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

var ErrNotFound = errors.New("channel not found")

type Bot struct {
	ChannelID uuid.UUID
	ServiceID uuid.UUID
	Active    bool
	Adapter   messenger.Adapter
	Token     string
	encrypted []byte
}

type Opener struct {
	q        sqlc.Querier
	adapters messenger.Adapters
	box      *secret.Box
	log      *slog.Logger
}

func NewOpener(q sqlc.Querier, adapters messenger.Adapters, box *secret.Box, log *slog.Logger) *Opener {
	return &Opener{q: q, adapters: adapters, box: box, log: log}
}

func (o *Opener) Open(ctx context.Context, channelID uuid.UUID) (Bot, error) {
	ch, err := o.q.GetBotChannel(ctx, channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Bot{}, ErrNotFound
	}
	if err != nil {
		return Bot{}, fmt.Errorf("get channel: %w", err)
	}
	adapter, err := o.adapters.Find(ch.Platform)
	if err != nil {
		return Bot{}, err
	}
	token, err := o.box.Decrypt(ch.Token)
	if err != nil {
		return Bot{}, fmt.Errorf("decrypt token: %w", err)
	}
	return Bot{
		ChannelID: channelID,
		ServiceID: ch.ServiceID,
		Active:    ch.Active,
		Adapter:   adapter,
		Token:     token,
		encrypted: ch.Token,
	}, nil
}
