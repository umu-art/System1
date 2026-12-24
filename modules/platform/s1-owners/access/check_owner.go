package access

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

func (c *Checker) CheckOwner(ctx context.Context, user sharedaccess.User, ownerID uuid.UUID) error {
	visible, err := c.q.CanUserSeeOwner(ctx, sqlc.CanUserSeeOwnerParams{
		OwnerID:         ownerID,
		UserID:          user.ID,
		CanSeeAllOwners: CanSeeAllOwners(user),
	})
	if err != nil {
		return fmt.Errorf("check owner access: %w", err)
	}
	if !visible {
		return apperr.NotFound("owner not found")
	}
	return nil
}
