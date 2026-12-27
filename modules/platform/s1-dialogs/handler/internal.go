package handler

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

const maxRemoveDialogs = 1000

type Internal struct {
	client  *service.Client
	dialog  *service.Dialog
	message *service.Message
}

func NewInternal(client *service.Client, dialog *service.Dialog, message *service.Message) *Internal {
	return &Internal{client: client, dialog: dialog, message: message}
}

func (h *Internal) InternalCreateClient(c echo.Context) error {
	req, err := readCreateClientRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.client.Create(c.Request().Context(), req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Internal) InternalUpdateClient(c echo.Context) error {
	var req dialogsapi.UpdateClientRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("clientId", req.ClientId)
	if err != nil {
		return err
	}
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if err := checkClient(req.DisplayName, req.Language, req.Phone, req.Email); err != nil {
		return err
	}
	dto, err := h.client.Update(c.Request().Context(), id, req)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Internal) InternalCreateDialog(c echo.Context) error {
	clientID, serviceID, typ, err := readCreateDialogRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.dialog.Create(c.Request().Context(), clientID, serviceID, typ)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Internal) InternalMarkDialogClientBlocked(c echo.Context) error {
	return h.setDialogStatus(c, dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT)
}

func (h *Internal) InternalMarkDialogClientUnblocked(c echo.Context) error {
	return h.setDialogStatus(c, dialogsapi.DIALOGSTATUS_ACTIVE)
}

func (h *Internal) setDialogStatus(c echo.Context, status dialogsapi.DialogStatus) error {
	var req dialogsapi.DialogRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return err
	}
	if err := h.dialog.SetStatus(c.Request().Context(), id, status); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func (h *Internal) InternalRemoveDialogs(c echo.Context) error {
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
	if err := h.dialog.RemoveBatch(c.Request().Context(), ids); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func (h *Internal) InternalCreateMessage(c echo.Context) error {
	in, err := readCreateMessageRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.message.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h *Internal) InternalReportMessageDelivery(c echo.Context) error {
	var req dialogsapi.MessageDeliveryRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("messageId", req.MessageId)
	if err != nil {
		return err
	}
	if err := maxLen(field{"externalId", req.ExternalId, 255}); err != nil {
		return err
	}
	var externalID *string
	switch req.Result {
	case dialogsapi.MESSAGEDELIVERYRESULT_SENT:
		if req.ExternalId != "" {
			externalID = &req.ExternalId
		}
	case dialogsapi.MESSAGEDELIVERYRESULT_FAILED:
	default:
		return apperr.Invalid("result must be sent or failed")
	}
	if err := h.message.ReportDelivery(c.Request().Context(), id, req.Result, externalID); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func (h *Internal) InternalTakeMessage(c echo.Context) error {
	id, err := readMessageID(c)
	if err != nil {
		return err
	}
	dto, err := h.message.Take(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Internal) InternalMarkMessageProcessed(c echo.Context) error {
	id, err := readMessageID(c)
	if err != nil {
		return err
	}
	if err := h.message.MarkProcessed(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
