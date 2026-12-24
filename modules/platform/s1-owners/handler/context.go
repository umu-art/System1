package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/auth"
	"system1/platform/s1-owners/access"
)

type Context struct{}

func NewContext() *Context {
	return &Context{}
}

func (h *Context) GetContext(c echo.Context) error {
	user := auth.CurrentUser(c)
	return c.JSON(http.StatusOK, ownersapi.OwnerContextDto{
		OwnerId:               user.ID.String(),
		CanSeeAllOwners:       access.CanSeeAllOwners(user),
		CanSeeAllServices:     user.CanSeeAllServices(),
		CanUseAdminOperations: user.CanUseAdminOperations(),
	})
}
