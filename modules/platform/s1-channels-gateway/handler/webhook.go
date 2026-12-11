package handler

import (
	"fmt"
	"io"
	"net/http"

	"github.com/labstack/echo/v4"

	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/service"
)

type Webhook struct {
	svc *service.Webhook
}

func NewWebhook(svc *service.Webhook) *Webhook {
	return &Webhook{svc: svc}
}

func (h *Webhook) ReceiveUpdate(c echo.Context) error {
	channelID, err := httpx.QueryUUID(c, "channelId")
	if err != nil {
		return err
	}
	body, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if err := h.svc.Receive(c.Request().Context(), channelID, c.Request().Header, body); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
