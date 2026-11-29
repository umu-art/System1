package handler

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

const maxRemoveDialogs = 1000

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

func (h *Dialog) GetDialog(c echo.Context) error {
	id, err := parseUUID("id", c.QueryParam("id"))
	if err != nil {
		return err
	}
	serviceID, err := parseUUID("serviceId", c.QueryParam("serviceId"))
	if err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), id, serviceID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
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

func (h *Dialog) RemoveDialogs(c echo.Context) error {
	var req dialogsapi.RemoveDialogsRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	if len(req.DialogIds) < 1 || len(req.DialogIds) > maxRemoveDialogs {
		return apperr.Invalid(fmt.Sprintf("dialogIds must contain from 1 to %d ids", maxRemoveDialogs))
	}
	ids := make([]uuid.UUID, len(req.DialogIds))
	for i, v := range req.DialogIds {
		id, err := uuid.Parse(v)
		if err != nil {
			return apperr.Invalid("dialogIds must contain uuids")
		}
		ids[i] = id
	}
	if err := h.svc.RemoveBatch(c.Request().Context(), ids); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
