package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-owners/access"
	"system1/platform/s1-owners/store/sqlc"
)

const uniqueEmail = "uk_owners_email"

type Owner struct {
	tx    Tx
	q     sqlc.Querier
	users *access.Users
}

func NewOwner(tx Tx, q sqlc.Querier, users *access.Users) *Owner {
	return &Owner{tx: tx, q: q, users: users}
}

func (s *Owner) Create(ctx context.Context, userID uuid.UUID, req ownersapi.CreateOwnerRequest) (ownersapi.OwnerDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.OwnerDto{}, err
	}
	if !user.CanCreateOwner() {
		return ownersapi.OwnerDto{}, apperr.Forbidden("not allowed to create owners")
	}
	row, err := s.q.CreateOwner(ctx, sqlc.CreateOwnerParams{
		FirstName: nullable(req.FirstName),
		LastName:  nullable(req.LastName),
		Email:     req.Email,
	})
	if name, ok := pg.UniqueViolation(err); ok && name == uniqueEmail {
		return ownersapi.OwnerDto{}, apperr.Wrap(apperr.KindConflict, "email already taken", err)
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("create owner: %w", pg.MapErr(err))
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

func (s *Owner) Get(ctx context.Context, userID, id uuid.UUID) (ownersapi.OwnerDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.OwnerDto{}, err
	}
	row, err := s.q.GetOwner(ctx, sqlc.GetOwnerParams{
		ID:              id,
		UserID:          user.ID,
		CanSeeAllOwners: user.CanSeeAllOwners(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("get owner: %w", err)
	}
	return ownerDto(row), nil
}

func (s *Owner) Update(ctx context.Context, userID, id uuid.UUID, firstName, lastName string) (ownersapi.OwnerDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.OwnerDto{}, err
	}
	row, err := s.q.UpdateOwner(ctx, sqlc.UpdateOwnerParams{
		ID:              id,
		UserID:          user.ID,
		CanSeeAllOwners: user.CanSeeAllOwners(),
		FirstName:       nullable(firstName),
		LastName:        nullable(lastName),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("update owner: %w", err)
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

func (s *Owner) Delete(ctx context.Context, userID, id uuid.UUID) error {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(q sqlc.Querier) error {
		n, err := q.RemoveOwner(ctx, sqlc.RemoveOwnerParams{
			ID:              id,
			UserID:          user.ID,
			CanSeeAllOwners: user.CanSeeAllOwners(),
		})
		if err != nil {
			return fmt.Errorf("remove owner: %w", err)
		}
		if n == 0 {
			return apperr.NotFound("owner not found")
		}
		if err := q.RemoveOwnerServices(ctx, id); err != nil {
			return fmt.Errorf("remove owner services: %w", err)
		}
		return nil
	})
}

func (s *Owner) List(ctx context.Context, userID uuid.UUID, page, size int32) (ownersapi.OwnerPageDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.OwnerPageDto{}, err
	}
	rows, err := s.q.ListOwners(ctx, sqlc.ListOwnersParams{
		UserID:          user.ID,
		CanSeeAllOwners: user.CanSeeAllOwners(),
		Skip:            int64(page) * int64(size),
		Size:            size,
	})
	if err != nil {
		return ownersapi.OwnerPageDto{}, fmt.Errorf("list owners: %w", err)
	}
	total, err := s.q.CountOwners(ctx, sqlc.CountOwnersParams{
		UserID:          user.ID,
		CanSeeAllOwners: user.CanSeeAllOwners(),
	})
	if err != nil {
		return ownersapi.OwnerPageDto{}, fmt.Errorf("count owners: %w", err)
	}
	items := make([]ownersapi.OwnerDto, len(rows))
	for i, row := range rows {
		items[i] = ownerDto(sqlc.GetOwnerRow(row))
	}
	return ownersapi.OwnerPageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func ownerDto(row sqlc.GetOwnerRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		FirstName: emptyIfNil(row.FirstName),
		LastName:  emptyIfNil(row.LastName),
		Email:     row.Email,
		Created:   row.Created,
	}
}

func emptyIfNil(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
