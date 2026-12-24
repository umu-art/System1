package access

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"system1/platform/internal/access/sqlc"
	"system1/platform/internal/apperr"
)

const serviceNotFound = "service not found"

func (c *Checker) CheckService(ctx context.Context, user User, serviceID uuid.UUID) error {
	visible, err := c.canUserSeeService(ctx, user, serviceID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.NotFound(serviceNotFound)
	}
	return nil
}

func (c *Checker) CheckServiceInBody(ctx context.Context, user User, serviceID uuid.UUID) error {
	visible, err := c.canUserSeeService(ctx, user, serviceID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.Unprocessable(serviceNotFound)
	}
	return nil
}

func (c *Checker) canUserSeeService(ctx context.Context, user User, serviceID uuid.UUID) (bool, error) {
	visible, err := c.q.CanUserSeeService(ctx, sqlc.CanUserSeeServiceParams{
		ServiceID:         serviceID,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
	})
	if err != nil {
		return false, fmt.Errorf("check service access: %w", err)
	}
	return visible, nil
}
