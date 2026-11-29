package handler

import (
	"math"
	"net/http"

	"github.com/labstack/echo/v4"

	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/service"
)

type Channel struct {
	svc *service.Channel
}

func NewChannel(svc *service.Channel) *Channel {
	return &Channel{svc: svc}
}

func (h *Channel) CreateChannel(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Channel) GetChannel(c echo.Context) error {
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

func (h *Channel) UpdateChannel(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Channel) DeleteChannel(_ echo.Context) error {
	return apperr.NotImplemented()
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
	dto, err := h.svc.List(c.Request().Context(), serviceID, status, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
