package access

import (
	"context"

	"github.com/google/uuid"

	sharedaccess "system1/platform/internal/access"
)

type OwnerScope struct {
	all     bool
	ownerID uuid.UUID
}

func (s OwnerScope) AllOwners() bool {
	return s.all
}

func (s OwnerScope) OwnerID() uuid.UUID {
	return s.ownerID
}

func OwnerListScope(user sharedaccess.User) OwnerScope {
	if CanSeeAllOwners(user) {
		return OwnerScope{all: true}
	}
	return OwnerScope{ownerID: user.ID}
}

func (c *Checker) ServiceListScope(ctx context.Context, user sharedaccess.User, ownerID *uuid.UUID) (OwnerScope, error) {
	if ownerID != nil {
		if err := c.CheckOwner(ctx, user, *ownerID); err != nil {
			return OwnerScope{}, err
		}
		return OwnerScope{ownerID: *ownerID}, nil
	}
	if user.CanSeeAllServices() {
		return OwnerScope{all: true}, nil
	}
	return OwnerScope{ownerID: user.ID}, nil
}

func CanSeeAllOwners(user sharedaccess.User) bool {
	return user.IsAdmin()
}
