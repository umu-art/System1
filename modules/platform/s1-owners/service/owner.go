package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"golang.org/x/crypto/bcrypt"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-owners/store/sqlc"
)

// passwordCost — сложность bcrypt для хэша пароля.
const passwordCost = 12

const (
	uniqueUsername = "uk_owners_username"
	uniqueEmail    = "uk_owners_email"
)

type Owner struct {
	q sqlc.Querier
}

func NewOwner(q sqlc.Querier) *Owner {
	return &Owner{q: q}
}

// Create регистрирует владельца, пароль сохраняется только в виде хэша.
func (s *Owner) Create(ctx context.Context, req ownersapi.CreateOwnerRequest) (ownersapi.OwnerDto, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), passwordCost)
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("hash password: %w", err)
	}
	row, err := s.q.CreateOwner(ctx, sqlc.CreateOwnerParams{
		Username:     req.Username,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Email:        req.Email,
		PasswordHash: string(hash),
	})
	if name, ok := pg.UniqueViolation(err); ok {
		switch name {
		case uniqueUsername:
			return ownersapi.OwnerDto{}, apperr.Wrap(apperr.KindConflict, "username already taken", err)
		case uniqueEmail:
			return ownersapi.OwnerDto{}, apperr.Wrap(apperr.KindConflict, "email already taken", err)
		}
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("create owner: %w", pg.MapErr(err))
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

// Get возвращает неудалённого владельца.
func (s *Owner) Get(ctx context.Context, id uuid.UUID) (ownersapi.OwnerDto, error) {
	row, err := s.q.GetOwner(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("get owner: %w", err)
	}
	return ownerDto(row), nil
}

// Update заменяет имя и фамилию неудалённого владельца.
func (s *Owner) Update(ctx context.Context, id uuid.UUID, firstName, lastName string) (ownersapi.OwnerDto, error) {
	row, err := s.q.UpdateOwner(ctx, sqlc.UpdateOwnerParams{ID: id, FirstName: firstName, LastName: lastName})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("update owner: %w", err)
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

func ownerDto(row sqlc.GetOwnerRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		Username:  row.Username,
		FirstName: row.FirstName,
		LastName:  row.LastName,
		Email:     row.Email,
		Created:   row.Created,
	}
}
