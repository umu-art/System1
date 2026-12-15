package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

// codeRange — сколько всего кодов из 6 цифр.
const codeRange = 1_000_000

// CodeSender отправляет код входа на email.
type CodeSender interface {
	SendLoginCode(ctx context.Context, to, code string, ttl time.Duration) error
}

// CodeSettings — срок жизни кода, число попыток его ввести и как часто его можно запрашивать.
type CodeSettings struct {
	TTL            time.Duration
	MaxAttempts    int32
	ResendInterval time.Duration
}

// Auth входит по коду из письма и отвечает, кто вошёл.
type Auth struct {
	q       sqlc.Querier
	tokens  *Tokens
	sender  CodeSender
	codes   CodeSettings
	allowed AllowedEmails
}

func NewAuth(q sqlc.Querier, tokens *Tokens, sender CodeSender, codes CodeSettings, allowed AllowedEmails) *Auth {
	return &Auth{q: q, tokens: tokens, sender: sender, codes: codes, allowed: allowed}
}

// SendCode сохраняет новый код для email и отправляет его письмом; email уже в нижнем регистре.
func (s *Auth) SendCode(ctx context.Context, email string) error {
	if err := s.allowed.Check(email); err != nil {
		return err
	}
	code, err := newCode()
	if err != nil {
		return err
	}
	hash := hashCode(code)
	n, err := s.q.SaveLoginCode(ctx, sqlc.SaveLoginCodeParams{
		Email:          email,
		Ttl:            interval(s.codes.TTL),
		CodeHash:       hash,
		ResendInterval: interval(s.codes.ResendInterval),
	})
	if err != nil {
		return fmt.Errorf("save login code: %w", err)
	}
	if n == 0 {
		return apperr.TooManyRequests("code was sent recently")
	}
	if err := s.sender.SendLoginCode(ctx, email, code, s.codes.TTL); err != nil {
		// Удаляем неотправленный код, чтобы можно было сразу запросить новый; ctx мог уже истечь.
		if _, derr := s.q.DeleteLoginCode(context.WithoutCancel(ctx), sqlc.DeleteLoginCodeParams{Email: email, CodeHash: hash}); derr != nil {
			return fmt.Errorf("send login code: %w; delete login code: %w", err, derr)
		}
		return fmt.Errorf("send login code: %w", err)
	}
	return nil
}

// Login проверяет код, находит или создаёт владельца с этим email и выпускает ему токен; email уже в нижнем регистре.
func (s *Auth) Login(ctx context.Context, email, code string) (ownersapi.OwnerDto, string, error) {
	hash := hashCode(code)
	stored, err := s.q.UseLoginAttempt(ctx, sqlc.UseLoginAttemptParams{Email: email, MaxAttempts: s.codes.MaxAttempts})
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
	row, token, err := signInByEmail(ctx, s.q, s.tokens, s.allowed, email, func() (sqlc.GetOwnerWithRoleRow, error) {
		created, err := s.q.CreateOwnerByEmail(ctx, email)
		return sqlc.GetOwnerWithRoleRow(created), err
	})
	if err != nil {
		return ownersapi.OwnerDto{}, "", err
	}
	return authOwnerDto(row), token, nil
}

// signInByEmail проверяет email по allowed, находит или создаёт владельца через create и выпускает ему токен.
func signInByEmail(ctx context.Context, q sqlc.Querier, tokens *Tokens, allowed AllowedEmails, email string, create func() (sqlc.GetOwnerWithRoleRow, error)) (sqlc.GetOwnerWithRoleRow, string, error) {
	if err := allowed.Check(email); err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	row, err := ownerByEmail(ctx, q, email, create)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	token, err := tokens.Issue(row.ID, row.Role)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	return row, token, nil
}

// ownerByEmail находит неудалённого владельца по email, а если его нет, создаёт его через create.
func ownerByEmail(ctx context.Context, q sqlc.Querier, email string, create func() (sqlc.GetOwnerWithRoleRow, error)) (sqlc.GetOwnerWithRoleRow, error) {
	row, err := q.GetOwnerByEmail(ctx, email)
	if err == nil {
		return sqlc.GetOwnerWithRoleRow(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner by email: %w", err)
	}
	created, err := create()
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("create owner: %w", err)
	}
	// Владельца с этим email только что создал параллельный запрос.
	row, err = q.GetOwnerByEmail(ctx, email)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner by email: %w", err)
	}
	return sqlc.GetOwnerWithRoleRow(row), nil
}

// Me возвращает владельца, который вошёл; удалённый владелец считается не вошедшим.
func (s *Auth) Me(ctx context.Context, id uuid.UUID) (ownersapi.OwnerDto, error) {
	row, err := s.q.GetOwnerWithRole(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("get owner with role: %w", err)
	}
	return authOwnerDto(row), nil
}

// UpdateMe заменяет имя и фамилию владельца, который вошёл.
func (s *Auth) UpdateMe(ctx context.Context, id uuid.UUID, firstName, lastName string) (ownersapi.OwnerDto, error) {
	row, err := s.q.UpdateOwner(ctx, sqlc.UpdateOwnerParams{ID: id, FirstName: nullable(firstName), LastName: nullable(lastName)})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.Unauthenticated("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("update owner: %w", err)
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

// newCode возвращает случайный код из 6 цифр.
func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(codeRange))
	if err != nil {
		return "", fmt.Errorf("generate login code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}

// hashCode возвращает SHA-256 кода в hex, в базе хранится только он.
func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func authOwnerDto(row sqlc.GetOwnerWithRoleRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		FirstName: value(row.FirstName),
		LastName:  value(row.LastName),
		Email:     row.Email,
		Created:   row.Created,
	}
}
