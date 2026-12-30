package workflowhttp

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
)

type ownerIDKey struct{}

func OwnerID(ctx context.Context) string {
	id, _ := ctx.Value(ownerIDKey{}).(string)
	return id
}

func ownerPublicKey() (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("JWT_PUBLIC_KEY"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "Owner session verification is not configured")
	}
	return ed25519.PublicKey(key), nil
}

func sessionOwner(r *http.Request) (string, error) {
	cookie, err := r.Cookie(Env("AUTH_COOKIE_NAME", "s1_token"))
	if err != nil || cookie.Value == "" {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	key, err := ownerPublicKey()
	if err != nil {
		return "", err
	}

	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(cookie.Value, &claims, func(*jwt.Token) (any, error) {
		return key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	return id.String(), nil
}

func AuthenticatedOwner(r *http.Request, db *pgxpool.Pool) (string, error) {
	id, err := sessionOwner(r)
	if err != nil {
		return "", err
	}
	var active bool
	err = db.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM owners.owners WHERE id=$1 AND NOT removed)", id).Scan(&active)
	if err != nil {
		return "", echo.NewHTTPError(http.StatusServiceUnavailable, "Owner check unavailable").SetInternal(err)
	}
	if !active {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	return id, nil
}

func RequireOwner(e *echo.Echo, db *pgxpool.Pool, applies func(echo.Context) bool) {
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !applies(c) {
				return next(c)
			}
			r := c.Request()
			id, err := AuthenticatedOwner(r, db)
			if err != nil {
				return err
			}
			query, err := url.ParseQuery(r.URL.RawQuery)
			if err != nil {
				return echo.NewHTTPError(http.StatusBadRequest, "Invalid query string")
			}
			if values, ok := query["userId"]; ok {
				if len(values) != 1 {
					return echo.NewHTTPError(http.StatusBadRequest, "Expected one userId")
				}
				legacyID, err := UUID(values[0], "userId")
				if err != nil {
					return err
				}
				if legacyID != id {
					return echo.NewHTTPError(http.StatusNotFound)
				}
			}
			c.SetRequest(r.WithContext(context.WithValue(r.Context(), ownerIDKey{}, id)))
			return next(c)
		}
	})
}
