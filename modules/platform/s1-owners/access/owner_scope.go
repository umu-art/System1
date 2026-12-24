package access

import (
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

func CanSeeAllOwners(user sharedaccess.User) bool {
	return user.IsAdmin()
}
