package handler

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/access"
	"system1/platform/s1-dialogs/service"
)

type Dialog struct {
	access *access.Checker
	svc    *service.Dialog
}

func NewDialog(checker *access.Checker, svc *service.Dialog) *Dialog {
	return &Dialog{access: checker, svc: svc}
}

func (h *Dialog) CreateDialog(c echo.Context) error {
	clientID, serviceID, typ, err := readCreateDialogRequest(c)
	if err != nil {
		return err
	}
	if err := h.access.CheckAdmin(auth.CurrentUser(c)); err != nil {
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
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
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
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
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
	if err := h.access.CheckService(c.Request().Context(), auth.CurrentUser(c), serviceID); err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), serviceID, clientID, status, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}
