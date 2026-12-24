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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
	"system1/platform/s1-owners/token"
)

const codeRange = 1_000_000

type CodeSender interface {
	SendLoginCode(ctx context.Context, to, code string, ttl time.Duration) error
}

type CodeSettings struct {
	TTL            time.Duration
	MaxAttempts    int32
	ResendInterval time.Duration
}

// Login ждёт email уже в нижнем регистре.
type Login struct {
	q       sqlc.Querier
	tokens  *token.Issuer
	sender  CodeSender
	codes   CodeSettings
	allowed AllowedEmails
}

func NewLogin(q sqlc.Querier, tokens *token.Issuer, sender CodeSender, codes CodeSettings, allowed AllowedEmails) *Login {
	return &Login{q: q, tokens: tokens, sender: sender, codes: codes, allowed: allowed}
}

func (s *Login) SendCode(ctx context.Context, email string) error {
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

func (s *Login) SignInWithCode(ctx context.Context, email, code string) (ownersapi.OwnerDto, string, error) {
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
	owner, token, err := s.signInByEmail(ctx, email, func() (sqlc.GetOwnerWithRoleRow, error) {
		created, err := s.q.CreateOwnerByEmail(ctx, email)
		return sqlc.GetOwnerWithRoleRow(created), err
	})
	if err != nil {
		return ownersapi.OwnerDto{}, "", err
	}
	return ownerWithRoleDto(owner), token, nil
}

func (s *Login) signInByEmail(ctx context.Context, email string, create func() (sqlc.GetOwnerWithRoleRow, error)) (sqlc.GetOwnerWithRoleRow, string, error) {
	if err := s.allowed.Check(email); err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	owner, err := s.findOrCreateOwner(ctx, email, create)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	token, err := s.tokens.Issue(owner.ID, owner.Role)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, "", err
	}
	return owner, token, nil
}

func (s *Login) findOrCreateOwner(ctx context.Context, email string, create func() (sqlc.GetOwnerWithRoleRow, error)) (sqlc.GetOwnerWithRoleRow, error) {
	row, err := s.q.GetOwnerByEmail(ctx, email)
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
	row, err = s.q.GetOwnerByEmail(ctx, email)
	if err != nil {
		return sqlc.GetOwnerWithRoleRow{}, fmt.Errorf("get owner by email: %w", err)
	}
	return sqlc.GetOwnerWithRoleRow(row), nil
}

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

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}
