package channels

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

func (o *Opener) DisableIfUnauthorized(ctx context.Context, bot Bot, err error) {
	var me *messenger.Error
	if !errors.As(err, &me) || me.Status != http.StatusUnauthorized {
		return
	}
	if err := o.q.DisableChannel(ctx, sqlc.DisableChannelParams{ID: bot.ChannelID, Token: bot.encrypted}); err != nil {
		o.log.WarnContext(ctx, "channel not disabled", slog.String("channel.id", bot.ChannelID.String()), slog.String("exception.message", err.Error()))
		return
	}
	o.log.WarnContext(ctx, "channel disabled: invalid token", slog.String("channel.id", bot.ChannelID.String()))
}
