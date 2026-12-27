package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/internal/apperr"
)

const channelNotFound = "channel not found"

func (c *Checker) CheckChannel(ctx context.Context, user sharedaccess.User, channelID uuid.UUID) error {
	serviceID, err := c.q.GetChannelServiceID(ctx, channelID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound(channelNotFound)
	}
	if err != nil {
		return fmt.Errorf("get channel service: %w", err)
	}
	visible, err := c.CanUserSeeService(ctx, user, serviceID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.NotFound(channelNotFound)
	}
	return nil
}
