package workflowhttp

import (
	"context"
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

func sessionOwner(r *http.Request) (string, error) {
	cookie, err := r.Cookie(Env("AUTH_COOKIE_NAME", "s1_token"))
	if err != nil || cookie.Value == "" {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		return "", echo.NewHTTPError(http.StatusServiceUnavailable, "Owner session verification is not configured")
	}

	var claims jwt.RegisteredClaims
	_, err = jwt.ParseWithClaims(cookie.Value, &claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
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
