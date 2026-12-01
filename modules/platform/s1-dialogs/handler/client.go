package handler

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

type Client struct {
	svc *service.Client
}

func NewClient(svc *service.Client) *Client {
	return &Client{svc: svc}
}

func (h *Client) CreateClient(c echo.Context) error {
	var req dialogsapi.CreateClientRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if req.DisplayName == "" {
		return apperr.Invalid("displayName is required")
	}
	if err := maxLen(
		field{"displayName", req.DisplayName, 255},
		field{"language", req.Language, 10},
		field{"phone", req.Phone, 50},
		field{"email", req.Email, 255},
	); err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Client) UpdateClient(_ echo.Context) error {
	return apperr.NotImplemented()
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
	dto, err := h.svc.List(c.Request().Context(), serviceID, blocked, restricted, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Client) BlockClient(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Client) UnblockClient(_ echo.Context) error {
	return apperr.NotImplemented()
}
