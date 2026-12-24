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
	clientID, serviceID, typ, err := readCreateDialogRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), clientID, serviceID, typ)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func readCreateDialogRequest(c echo.Context) (clientID, serviceID uuid.UUID, typ dialogsapi.DialogType, err error) {
	var req dialogsapi.CreateDialogRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return uuid.Nil, uuid.Nil, "", err
	}
	clientID, err = parseUUID("clientId", req.ClientId)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", err
	}
	serviceID, err = parseUUID("serviceId", req.ServiceId)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", err
	}
	switch req.Type {
	case dialogsapi.DIALOGTYPE_PRIVATE, dialogsapi.DIALOGTYPE_GROUP:
	default:
		return uuid.Nil, uuid.Nil, "", apperr.Invalid("type must be private or group")
	}
	return clientID, serviceID, req.Type, nil
}

func (h *Dialog) GetDialog(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	dto, err := h.svc.Get(c.Request().Context(), id, serviceID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Dialog) DeleteDialog(c echo.Context) error {
	id, err := httpx.QueryUUID(c, "id")
	if err != nil {
		return err
	}
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	if err := h.svc.Remove(c.Request().Context(), id, serviceID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Dialog) ListDialogs(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	var clientID *uuid.UUID
	if c.QueryParam("clientId") != "" {
		id, err := httpx.QueryUUID(c, "clientId")
		if err != nil {
			return err
		}
		clientID = &id
	}
	var status *dialogsapi.DialogStatus
	if v := c.QueryParam("status"); v != "" {
		st := dialogsapi.DialogStatus(v)
		switch st {
		case dialogsapi.DIALOGSTATUS_ACTIVE, dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT:
		default:
			return apperr.Invalid("status must be active or client_blocked_bot")
		}
		status = &st
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), serviceID, clientID, status, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Dialog) MarkDialogClientBlocked(c echo.Context) error {
	return h.setStatus(c, dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT)
}

func (h *Dialog) MarkDialogClientUnblocked(c echo.Context) error {
	return h.setStatus(c, dialogsapi.DIALOGSTATUS_ACTIVE)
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

func (h *Dialog) setStatus(c echo.Context, status dialogsapi.DialogStatus) error {
	var req dialogsapi.DialogRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return err
	}
	if err := h.svc.SetStatus(c.Request().Context(), id, status); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
