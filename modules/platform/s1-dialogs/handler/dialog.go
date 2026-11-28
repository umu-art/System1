package handler

import (
	"net/http"

	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

type Dialog struct {
	svc *service.Dialog
}

func NewDialog(svc *service.Dialog) *Dialog {
	return &Dialog{svc: svc}
}

func (h *Dialog) CreateDialog(c echo.Context) error {
	var req dialogsapi.CreateDialogRequest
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
	switch req.Type {
	case dialogsapi.DIALOGTYPE_PRIVATE, dialogsapi.DIALOGTYPE_GROUP:
	default:
		return apperr.Invalid("type must be private or group")
	}
	dto, err := h.svc.Create(c.Request().Context(), clientID, serviceID, req.Type)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Dialog) GetDialog(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Dialog) DeleteDialog(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Dialog) ListDialogs(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Dialog) MarkDialogClientBlocked(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Dialog) MarkDialogClientUnblocked(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Dialog) RemoveDialogs(_ echo.Context) error {
	return apperr.NotImplemented()
}
