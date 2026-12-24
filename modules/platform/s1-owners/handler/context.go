package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/auth"
	"system1/platform/s1-owners/service"
)

type Context struct {
	svc *service.Context
}

func NewContext(svc *service.Context) *Context {
	return &Context{svc: svc}
}

func (h *Context) GetContext(c echo.Context) error {
	dto, err := h.svc.Get(c.Request().Context(), auth.UserID(c))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
