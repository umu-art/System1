package handler

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/access"
	"system1/platform/s1-channels-gateway/service"
)

const maxTokenLen = 255

type Channel struct {
	access *access.Checker
	svc    *service.Channel
}

func NewChannel(checker *access.Checker, svc *service.Channel) *Channel {
	return &Channel{access: checker, svc: svc}
}

func (h *Channel) CreateChannel(c echo.Context) error {
	var req gatewayapi.CreateChannelRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	serviceID, err := parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return err
	}
	switch req.Platform {
	case gatewayapi.CHANNELPLATFORM_TELEGRAM, gatewayapi.CHANNELPLATFORM_WHATSAPP,
		gatewayapi.CHANNELPLATFORM_VK, gatewayapi.CHANNELPLATFORM_MAX:
	default:
		return apperr.Invalid("platform must be telegram, whatsapp, vk or max")
	}
	token, err := parseToken(req.Token)
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), serviceID, req.Platform, token)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Channel) GetChannel(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.access.CheckChannel(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Channel) UpdateChannel(c echo.Context) error {
	var req gatewayapi.UpdateChannelRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("id", req.Id)
	if err != nil {
		return err
	}
	token, err := parseToken(req.Token)
	if err != nil {
		return err
	}
	if err := h.access.CheckChannel(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
		return err
	}
	dto, err := h.svc.UpdateToken(c.Request().Context(), id, token)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Channel) DeleteChannel(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.access.CheckChannel(c.Request().Context(), auth.CurrentUser(c), id); err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Channel) ListChannels(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	var status *gatewayapi.ChannelStatus
	if v := gatewayapi.ChannelStatus(c.QueryParam("status")); v != "" {
		switch v {
		case gatewayapi.CHANNELSTATUS_ACTIVE, gatewayapi.CHANNELSTATUS_DISABLED:
			status = &v
		default:
			return apperr.Invalid("status must be active or disabled")
		}
	}
	page, err := httpx.QueryInt(c, "page", 0, 0, math.MaxInt32)
	if err != nil {
		return err
	}
	size, err := httpx.QueryInt(c, "size", 20, 1, 100)
	if err != nil {
		return err
	}
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), serviceID, status, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func parseToken(value string) (string, error) {
	token := strings.TrimSpace(value)
	if token == "" {
		return "", apperr.Invalid("token is required")
	}
	if len(token) > maxTokenLen {
		return "", apperr.Invalid(fmt.Sprintf("token must be at most %d characters", maxTokenLen))
	}
	return token, nil
}

func parseUUID(name, value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, apperr.Invalid(name + " is required")
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, apperr.Invalid(name + " must be a uuid")
	}
	return id, nil
}
