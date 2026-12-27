package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/access"
	"system1/platform/s1-dialogs/service"
)

type Client struct {
	access *access.Checker
	svc    *service.Client
}

func NewClient(checker *access.Checker, svc *service.Client) *Client {
	return &Client{access: checker, svc: svc}
}

func (h *Client) CreateClient(c echo.Context) error {
	req, err := readCreateClientRequest(c)
	if err != nil {
		return err
	}
	if err := h.access.CheckAdmin(auth.CurrentUser(c)); err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func readCreateClientRequest(c echo.Context) (dialogsapi.CreateClientRequest, error) {
	var req dialogsapi.CreateClientRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return dialogsapi.CreateClientRequest{}, err
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if err := checkClient(req.DisplayName, req.Language, req.Phone, req.Email); err != nil {
		return dialogsapi.CreateClientRequest{}, err
	}
	return req, nil
}

func (h *Client) GetClient(c echo.Context) error {
	clientID, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), clientID, serviceID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Client) ListClients(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	blocked, err := httpx.QueryBool(c, "blocked")
	if err != nil {
		return err
	}
	restricted, err := httpx.QueryBool(c, "restricted")
	if err != nil {
		return err
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), serviceID, blocked, restricted, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Client) BlockClient(c echo.Context) error {
	return h.setBlocked(c, true)
}

func (h *Client) UnblockClient(c echo.Context) error {
	return h.setBlocked(c, false)
}

func (h *Client) setBlocked(c echo.Context, blocked bool) error {
	var req dialogsapi.ServiceClientRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	clientID, err := parseUUID("clientId", req.ClientId)
	if err != nil {
		return err
	}
	serviceID, err := parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return err
	}
	if err := h.access.CheckServiceInBody(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.SetBlocked(c.Request().Context(), clientID, serviceID, blocked)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

// checkClient проверяет данные клиента из профиля на платформе, displayName уже без крайних пробелов.
func checkClient(displayName, language, phone, email string) error {
	if displayName == "" {
		return apperr.Invalid("displayName is required")
	}
	return maxLen(
		field{"displayName", displayName, 255},
		field{"language", language, 10},
		field{"phone", phone, 50},
		field{"email", email, 255},
	)
}
