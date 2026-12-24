package service

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Tokens выпускает JWT владельцев, подписанные Ed25519.
type Tokens struct {
	key ed25519.PrivateKey
	ttl time.Duration
}

type claims struct {
	jwt.RegisteredClaims
	Role string `json:"role"`
}

// NewTokens создаёт Tokens из приватного ключа длиной 32 байта в кодировке base64.
func NewTokens(privateKey string, ttl time.Duration) (*Tokens, error) {
	seed, err := base64.StdEncoding.DecodeString(privateKey)
	if err != nil {
		return nil, errors.New("jwt private key must be base64")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("jwt private key must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	return &Tokens{key: ed25519.NewKeyFromSeed(seed), ttl: ttl}, nil
}

func (t *Tokens) PublicKey() ed25519.PublicKey {
	return t.key.Public().(ed25519.PublicKey)
}

// Issue выпускает токен владельца со сроком жизни ttl.
func (t *Tokens) Issue(ownerID uuid.UUID, role string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   ownerID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(t.ttl)),
		},
		Role: role,
	})
	s, err := token.SignedString(t.key)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return s, nil
}
