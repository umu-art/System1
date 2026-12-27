package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/internal/access/sqlc"
	"system1/platform/internal/apperr"
)

const roleAdmin = "admin"

type User struct {
	ID   uuid.UUID
	role string
}

func NewUser(id uuid.UUID, role string) User {
	return User{ID: id, role: role}
}

func (u User) IsAdmin() bool {
	return u.role == roleAdmin
}

func (u User) CanSeeAllServices() bool {
	return u.IsAdmin()
}

func (u User) CanUseAdminOperations() bool {
	return u.IsAdmin()
}

type Users struct {
	q sqlc.Querier
}

func NewUsers(q sqlc.Querier) *Users {
	return &Users{q: q}
}

func (s *Users) FindByID(ctx context.Context, id uuid.UUID) (User, error) {
	role, err := s.q.GetUserRole(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return User{}, fmt.Errorf("get user role: %w", err)
	}
	return NewUser(id, role), nil
}
