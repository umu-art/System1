package handler

import (
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/service"
)

const (
	maxNameLen     = 255
	maxEmailLen    = 255
	minPasswordLen = 8
	// maxPasswordLen — предел bcrypt: байты после 72-го не учитываются.
	maxPasswordLen = 72
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

type Owner struct {
	svc *service.Owner
}

func NewOwner(svc *service.Owner) *Owner {
	return &Owner{svc: svc}
}

func (h *Owner) CreateOwner(c echo.Context) error {
	var req ownersapi.CreateOwnerRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	if !usernamePattern.MatchString(req.Username) {
		return apperr.Invalid("username must be 3 to 32 latin letters, digits, '_', '.' or '-'")
	}
	var err error
	if req.FirstName, err = parseName("firstName", req.FirstName); err != nil {
		return err
	}
	if req.LastName, err = parseName("lastName", req.LastName); err != nil {
		return err
	}
	if err := checkEmail(req.Email); err != nil {
		return err
	}
	if len(req.Password) < minPasswordLen || len(req.Password) > maxPasswordLen {
		return apperr.Invalid(fmt.Sprintf("password must be %d to %d bytes", minPasswordLen, maxPasswordLen))
	}
	dto, err := h.svc.Create(c.Request().Context(), req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Owner) GetOwner(c echo.Context) error {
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

func (h *Owner) UpdateOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) DeleteOwner(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Owner) ListOwners(_ echo.Context) error {
	return apperr.NotImplemented()
}

// parseName убирает пробелы по краям имени и проверяет его длину.
func parseName(field, value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", apperr.Invalid(field + " is required")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return "", apperr.Invalid(fmt.Sprintf("%s must be at most %d characters", field, maxNameLen))
	}
	return name, nil
}

// checkEmail проверяет, что email — один голый адрес без имени и угловых скобок.
func checkEmail(email string) error {
	if email == "" {
		return apperr.Invalid("email is required")
	}
	if utf8.RuneCountInString(email) > maxEmailLen {
		return apperr.Invalid(fmt.Sprintf("email must be at most %d characters", maxEmailLen))
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return apperr.Invalid("email must be a valid address")
	}
	return nil
}
