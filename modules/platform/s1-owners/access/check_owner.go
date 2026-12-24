package access

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

const ownerNotFound = "owner not found"

func (c *Checker) CheckOwner(ctx context.Context, user sharedaccess.User, ownerID uuid.UUID) error {
	visible, err := c.canUserSeeOwner(ctx, user, ownerID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.NotFound(ownerNotFound)
	}
	return nil
}

func (c *Checker) CheckOwnerInBody(ctx context.Context, user sharedaccess.User, ownerID uuid.UUID) error {
	visible, err := c.canUserSeeOwner(ctx, user, ownerID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.Unprocessable(ownerNotFound)
	}
	return nil
}

func (c *Checker) canUserSeeOwner(ctx context.Context, user sharedaccess.User, ownerID uuid.UUID) (bool, error) {
	visible, err := c.q.CanUserSeeOwner(ctx, sqlc.CanUserSeeOwnerParams{
		OwnerID:         ownerID,
		UserID:          user.ID,
		CanSeeAllOwners: CanSeeAllOwners(user),
	})
	if err != nil {
		return false, fmt.Errorf("check owner access: %w", err)
	}
	return visible, nil
}
