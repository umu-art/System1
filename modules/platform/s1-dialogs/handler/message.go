package handler

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-dialogs/service"
)

type Message struct {
	svc *service.Message
}

func NewMessage(svc *service.Message) *Message {
	return &Message{svc: svc}
}

func (h *Message) CreateMessage(c echo.Context) error {
	var req dialogsapi.CreateMessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	in, err := messageInput(req)
	if err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func messageInput(req dialogsapi.CreateMessageRequest) (service.MessageInput, error) {
	dialogID, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return service.MessageInput{}, err
	}
	if strings.TrimSpace(req.Text) == "" {
		return service.MessageInput{}, apperr.Invalid("text is required")
	}
	if err := maxLen(field{"externalId", req.ExternalId, 255}); err != nil {
		return service.MessageInput{}, err
	}
	in := service.MessageInput{
		DialogID:  dialogID,
		Direction: req.Direction,
		Text:      req.Text,
	}
	if !req.SentAt.IsZero() {
		in.SentAt = &req.SentAt
	}
	switch req.Direction {
	case dialogsapi.MESSAGEDIRECTION_INBOUND:
		if req.MessageId != "" {
			return service.MessageInput{}, apperr.Invalid("messageId is only for outbound messages")
		}
		clientID, err := parseUUID("clientId", req.ClientId)
		if err != nil {
			return service.MessageInput{}, err
		}
		in.ClientID = &clientID
		if req.ExternalId != "" {
			in.ExternalID = &req.ExternalId
		}
	case dialogsapi.MESSAGEDIRECTION_OUTBOUND:
		if req.MessageId != "" {
			id, err := parseUUID("messageId", req.MessageId)
			if err != nil {
				return service.MessageInput{}, err
			}
			if id == uuid.Nil {
				return service.MessageInput{}, apperr.Invalid("messageId must be nonzero")
			}
			in.ID = &id
		}
		if req.ClientId != "" {
			return service.MessageInput{}, apperr.Invalid("clientId is only for inbound messages")
		}
		if req.ExternalId != "" {
			return service.MessageInput{}, apperr.Invalid("externalId is only for inbound messages")
		}
	default:
		return service.MessageInput{}, apperr.Invalid("direction must be inbound or outbound")
	}
	return in, nil
}

func (h *Message) GetMessage(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Message) ListMessages(_ echo.Context) error {
	return apperr.NotImplemented()
}

func (h *Message) ReportMessageDelivery(c echo.Context) error {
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
	if err := h.svc.ReportDelivery(c.Request().Context(), id, req.Result, externalID); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func (h *Message) TakeMessage(c echo.Context) error {
	var req dialogsapi.TakeMessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("messageId", req.MessageId)
	if err != nil {
		return err
	}
	var claimID *uuid.UUID
	if req.ClaimId != "" {
		claim, err := parseUUID("claimId", req.ClaimId)
		if err != nil {
			return err
		}
		if claim == uuid.Nil {
			return apperr.Invalid("claimId must be nonzero")
		}
		claimID = &claim
	}
	dto, err := h.svc.Take(c.Request().Context(), id, claimID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Message) MarkMessageProcessed(c echo.Context) error {
	var req dialogsapi.MessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("messageId", req.MessageId)
	if err != nil {
		return err
	}
	if err := h.svc.MarkProcessed(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}
