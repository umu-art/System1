package handler

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/access"
	"system1/platform/s1-owners/service"
)

const maxServiceNameLen = 1024

type Service struct {
	access *access.Checker
	svc    *service.Service
}

func NewService(checker *access.Checker, svc *service.Service) *Service {
	return &Service{access: checker, svc: svc}
}

func (h *Service) GetService(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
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
	if err := h.access.CheckOwnerInBody(c.Request().Context(), auth.CurrentUser(c), ownerID); err != nil {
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
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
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
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Service) ListServices(c echo.Context) error {
	ownerID, err := queryOptionalUUID(c, "ownerId")
	if err != nil {
		return err
	}
	page, err := httpx.QueryInt(c, "page", defaultPage, 0, math.MaxInt32)
	if err != nil {
		return err
	}
	size, err := httpx.QueryInt(c, "size", defaultPageSize, 1, maxPageSize)
	if err != nil {
		return err
	}
	scope, err := h.access.ServiceListScope(c.Request().Context(), auth.CurrentUser(c), ownerID)
	if err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), scope, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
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

// queryOptionalUUID читает необязательный query-параметр в формате UUID, без параметра возвращает nil.
func queryOptionalUUID(c echo.Context, name string) (*uuid.UUID, error) {
	if c.QueryParam(name) == "" {
		return nil, nil
	}
	id, err := httpx.QueryUUID(c, name)
	if err != nil {
		return nil, err
	}
	return &id, nil
}
