package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

const roleAdmin = "admin"

// Auth входит по коду из письма и отвечает, кто вошёл и что ему можно.
type Auth struct {
	q           sqlc.Querier
	tokens      *Tokens
	maxAttempts int32
}

func NewAuth(q sqlc.Querier, tokens *Tokens, maxAttempts int32) *Auth {
	return &Auth{q: q, tokens: tokens, maxAttempts: maxAttempts}
}

// Login проверяет код, находит или создаёт владельца с этим email и выпускает ему токен; email уже в нижнем регистре.
func (s *Auth) Login(ctx context.Context, email, code string) (ownersapi.OwnerDto, string, error) {
	hash := hashCode(code)
	stored, err := s.q.UseLoginAttempt(ctx, sqlc.UseLoginAttemptParams{Email: email, MaxAttempts: s.maxAttempts})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, "", apperr.Unauthenticated("invalid code")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, "", fmt.Errorf("use login attempt: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) != 1 {
		return ownersapi.OwnerDto{}, "", apperr.Unauthenticated("invalid code")
	}
	n, err := s.q.DeleteLoginCode(ctx, sqlc.DeleteLoginCodeParams{Email: email, CodeHash: hash})
	if err != nil {
		return ownersapi.OwnerDto{}, "", fmt.Errorf("delete login code: %w", err)
	}
	if n == 0 {
		return ownersapi.OwnerDto{}, "", apperr.Unauthenticated("invalid code")
	}
	row, err := s.ownerByEmail(ctx, email)
	if err != nil {
		return ownersapi.OwnerDto{}, "", err
	}
	token, err := s.tokens.Issue(row.ID, row.Role)
	if err != nil {
		return ownersapi.OwnerDto{}, "", err
	}
	return authOwnerDto(row), token, nil
}

// ownerByEmail находит неудалённого владельца по email, а если его нет, создаёт владельца только с email.
func (s *Auth) ownerByEmail(ctx context.Context, email string) (sqlc.GetOwnerWithRoleRow, error) {
	row, err := s.q.GetOwnerByEmail(ctx, email)
	if err == nil {
		return sqlc.GetOwnerWithRoleRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner by email: %w", err)
	}
	created, err := s.q.CreateOwnerByEmail(ctx, email)
	if err == nil {
		return sqlc.GetOwnerWithRoleRow(created), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("create owner by email: %w", err)
	}
	// Владельца с этим email только что создал параллельный запрос.
	row, err = s.q.GetOwnerByEmail(ctx, email)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner by email: %w", err)
	}
	return sqlc.GetOwnerWithRoleRow(row), nil
}

// Me возвращает владельца, который вошёл; удалённый владелец считается не вошедшим.
func (s *Auth) Me(ctx context.Context, id uuid.UUID) (ownersapi.OwnerDto, error) {
	row, err := s.current(ctx, id)
	if err != nil {
		return ownersapi.OwnerDto{}, err
	}
	return authOwnerDto(row), nil
}

// Context считает права владельца, который вошёл, по его текущей роли.
func (s *Auth) Context(ctx context.Context, id uuid.UUID) (ownersapi.OwnerContextDto, error) {
	row, err := s.current(ctx, id)
	if err != nil {
		return ownersapi.OwnerContextDto{}, err
	}
	admin := row.Role == roleAdmin
	return ownersapi.OwnerContextDto{
		OwnerId:           row.ID.String(),
		CanSeeAllOwners:   admin,
		CanSeeAllServices: admin,
	}, nil
}

func (s *Auth) current(ctx context.Context, id uuid.UUID) (sqlc.GetOwnerWithRoleRow, error) {
	row, err := s.q.GetOwnerWithRole(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetOwnerWithRoleRow{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner with role: %w", err)
	}
	return row, nil
}

// hashCode возвращает SHA-256 кода в hex, в базе хранится только он.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func authOwnerDto(row sqlc.GetOwnerWithRoleRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		Username:  value(row.Username),
		FirstName: value(row.FirstName),
		LastName:  value(row.LastName),
		Email:     row.Email,
		Created:   row.Created,
	}
}
