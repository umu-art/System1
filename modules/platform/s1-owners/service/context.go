package service

import (
	"context"

	"github.com/google/uuid"

	ownersapi "s1_owners_api/models"
	"system1/platform/s1-owners/access"
)

type Context struct {
	users *access.Users
}

func NewContext(users *access.Users) *Context {
	return &Context{users: users}
}

func (s *Context) Get(ctx context.Context, userID uuid.UUID) (ownersapi.OwnerContextDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.OwnerContextDto{}, err
	}
	return ownersapi.OwnerContextDto{
		OwnerId:           user.ID.String(),
		CanSeeAllOwners:   user.CanSeeAllOwners(),
		CanSeeAllServices: user.CanSeeAllServices(),
	}, nil
}
