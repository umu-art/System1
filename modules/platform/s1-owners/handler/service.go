package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/service"
)

type Service struct {
	svc *service.Service
}

func NewService(svc *service.Service) *Service {
	return &Service{svc: svc}
}

func (h *Service) GetService(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
