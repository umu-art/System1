package access

import (
	"context"

	"github.com/google/uuid"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/internal/access/sqlc"
)

type User struct {
	sharedaccess.User
}

func (u User) CanSeeAllOwners() bool {
	return u.IsAdmin()
}

func (u User) CanCreateOwner() bool {
	return u.IsAdmin()
}

type Users struct {
	shared *sharedaccess.Users
}

func NewUsers(q sqlc.Querier) *Users {
	return &Users{shared: sharedaccess.NewUsers(q)}
}

func (s *Users) FindByID(ctx context.Context, id uuid.UUID) (User, error) {
	user, err := s.shared.FindByID(ctx, id)
	if err != nil {
		return User{}, err
	}
	return User{User: user}, nil
}
