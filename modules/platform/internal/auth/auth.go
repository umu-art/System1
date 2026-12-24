package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/apperr"
)

const CookieName = "s1_token"

const userIDKey = "userID"

// ParsePublicKey читает публичный ключ длиной 32 байта в кодировке base64.
func ParsePublicKey(value string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, errors.New("jwt public key must be base64")
	}
	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("jwt public key must be %d bytes, got %d", ed25519.PublicKeySize, len(key))
	}
	return key, nil
}

// Parse проверяет подпись и срок жизни токена и возвращает id пользователя.
func Parse(key ed25519.PublicKey, token string) (uuid.UUID, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse token: %w", err)
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse token subject: %w", err)
	}
	return id, nil
}

// RequireUser пускает дальше только с действующим токеном и кладёт id пользователя в echo.Context.
func RequireUser(key ed25519.PublicKey) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			cookie, err := c.Cookie(CookieName)
			if err != nil || cookie.Value == "" {
				return apperr.Unauthenticated("token required")
			}
			id, err := Parse(key, cookie.Value)
			if err != nil {
				return apperr.Wrap(apperr.KindUnauthenticated, "invalid token", err)
			}
			c.Set(userIDKey, id)
			return next(c)
		}
	}
}

func UserID(c echo.Context) uuid.UUID {
	id, _ := c.Get(userIDKey).(uuid.UUID)
	return id
}
