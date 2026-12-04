package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

const roleAdmin = "admin"

// Context считает, что может делать владелец, по его роли.
type Context struct {
	q sqlc.Querier
}

func NewContext(q sqlc.Querier) *Context {
	return &Context{q: q}
}

// Get считает права владельца, который вошёл, по его текущей роли; удалённый владелец считается не вошедшим.
func (s *Context) Get(ctx context.Context, ownerID uuid.UUID) (ownersapi.OwnerContextDto, error) {
	row, err := s.q.GetOwnerWithRole(ctx, ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerContextDto{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerContextDto{}, fmt.Errorf("get owner with role: %w", err)
	}
	admin := row.Role == roleAdmin
	return ownersapi.OwnerContextDto{
		OwnerId:           row.ID.String(),
		CanSeeAllOwners:   admin,
		CanSeeAllServices: admin,
	}, nil
}
