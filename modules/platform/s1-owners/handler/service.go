package handler

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/service"
)

const maxServiceNameLen = 1024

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

func (h *Service) CreateService(c echo.Context) error {
	var req ownersapi.CreateServiceRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	ownerID, err := parseUUID("ownerId", req.OwnerId)
	if err != nil {
		return err
	}
	name, err := parseServiceName(req.Name)
	if err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), ownerID, name, strings.TrimSpace(req.Description))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Service) UpdateService(c echo.Context) error {
	var req ownersapi.UpdateServiceRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("id", req.Id)
	if err != nil {
		return err
	}
	name, err := parseServiceName(req.Name)
	if err != nil {
		return err
	}
	dto, err := h.svc.Update(c.Request().Context(), id, name, strings.TrimSpace(req.Description))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Service) DeleteService(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Service) ListServices(_ echo.Context) error {
	return apperr.NotImplemented()
}

// parseServiceName убирает пробелы по краям названия сервиса и проверяет его длину.
func parseServiceName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", apperr.Invalid("name is required")
	}
	if utf8.RuneCountInString(name) > maxServiceNameLen {
		return "", apperr.Invalid(fmt.Sprintf("name must be at most %d characters", maxServiceNameLen))
	}
	return name, nil
}
