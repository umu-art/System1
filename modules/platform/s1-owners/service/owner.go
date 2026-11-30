package service

import (
	"context"
	"fmt"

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
	return ownerDto(row), nil
}

func ownerDto(row sqlc.CreateOwnerRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		Username:  row.Username,
		FirstName: row.FirstName,
		LastName:  row.LastName,
		Email:     row.Email,
		Created:   row.Created,
	}
}
