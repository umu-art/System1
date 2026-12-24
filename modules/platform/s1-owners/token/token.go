package token

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type Issuer struct {
	key ed25519.PrivateKey
	ttl time.Duration
}

type claims struct {
	jwt.RegisteredClaims
	Role string `json:"role"`
}

func NewIssuer(privateKey string, ttl time.Duration) (*Issuer, error) {
	seed, err := base64.StdEncoding.DecodeString(privateKey)
	if err != nil {
		return nil, errors.New("jwt private key must be base64")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("jwt private key must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	return &Issuer{key: ed25519.NewKeyFromSeed(seed), ttl: ttl}, nil
}

func (i *Issuer) PublicKey() ed25519.PublicKey {
	return i.key.Public().(ed25519.PublicKey)
}

func (i *Issuer) Issue(ownerID uuid.UUID, role string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   ownerID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(i.ttl)),
		},
		Role: role,
	})
	s, err := token.SignedString(i.key)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return s, nil
}
