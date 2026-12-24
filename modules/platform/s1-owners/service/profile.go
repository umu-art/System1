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

type Profile struct {
	q sqlc.Querier
}

func NewProfile(q sqlc.Querier) *Profile {
	return &Profile{q: q}
}

func (s *Profile) Get(ctx context.Context, id uuid.UUID) (ownersapi.OwnerDto, error) {
	row, err := s.q.GetOwnerWithRole(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("get owner with role: %w", err)
	}
	return ownerWithRoleDto(row), nil
}

func (s *Profile) Update(ctx context.Context, id uuid.UUID, firstName, lastName string) (ownersapi.OwnerDto, error) {
	row, err := s.q.UpdateOwner(ctx, sqlc.UpdateOwnerParams{
		ID:              id,
		UserID:          id,
		CanSeeAllOwners: false,
		FirstName:       nullable(firstName),
		LastName:        nullable(lastName),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("update owner: %w", err)
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

func ownerWithRoleDto(row sqlc.GetOwnerWithRoleRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		FirstName: emptyIfNil(row.FirstName),
		LastName:  emptyIfNil(row.LastName),
		Email:     row.Email,
		Created:   row.Created,
	}
}
