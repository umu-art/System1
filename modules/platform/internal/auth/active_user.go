package auth

import (
	"crypto/ed25519"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/access"
)

const currentUserKey = "currentUser"

func RequireActiveUser(key ed25519.PublicKey, users *access.Users) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id, err := readUserIDFromCookie(c, key)
			if err != nil {
				return err
			}
			user, err := users.FindByID(c.Request().Context(), id)
			if err != nil {
				return err
			}
			c.Set(currentUserKey, user)
			return next(c)
		}
	}
}

func CurrentUser(c echo.Context) access.User {
	user, _ := c.Get(currentUserKey).(access.User)
	return user
}
