package handler

import (
	"net/http"
	"regexp"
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
	in, err := readCreateMessageRequest(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.Create(c.Request().Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, dto)
}

func readCreateMessageRequest(c echo.Context) (service.MessageInput, error) {
	var req dialogsapi.CreateMessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return service.MessageInput{}, err
	}
	dialogID, err := parseUUID("dialogId", req.DialogId)
	if err != nil {
		return service.MessageInput{}, err
	}
	if strings.TrimSpace(req.Text) == "" && len(req.FileIds) == 0 {
		return service.MessageInput{}, apperr.Invalid("text or fileIds is required")
	}
	if err := maxLen(field{"externalId", req.ExternalId, 255}); err != nil {
		return service.MessageInput{}, err
	}
	fileIDs, err := parseFileIDs(req.FileIds)
	if err != nil {
		return service.MessageInput{}, err
	}
	if err := checkButtons(req.Buttons); err != nil {
		return service.MessageInput{}, err
	}
	in := service.MessageInput{
		DialogID:  dialogID,
		Direction: req.Direction,
		FileIDs:   fileIDs,
		Buttons:   req.Buttons,
	}
	if strings.TrimSpace(req.Text) != "" {
		in.Text = &req.Text
	}
	if !req.SentAt.IsZero() {
		in.SentAt = &req.SentAt
	}
	switch req.Direction {
	case dialogsapi.MESSAGEDIRECTION_INBOUND:
		clientID, err := parseUUID("clientId", req.ClientId)
		if err != nil {
			return service.MessageInput{}, err
		}
		in.ClientID = &clientID
		if len(req.Buttons) != 0 {
			return service.MessageInput{}, apperr.Invalid("buttons are only for outbound messages")
		}
		if req.ExternalId != "" {
			in.ExternalID = &req.ExternalId
		}
	case dialogsapi.MESSAGEDIRECTION_OUTBOUND:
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

var (
	buttonCommand = regexp.MustCompile(`^/[a-z0-9_]{1,32}$`)
	buttonURL     = regexp.MustCompile(`^(?:https?|tg)://[^\s]+$`)
)

// checkButtons проверяет, что у каждой кнопки есть подпись и ровно одно из command или url.
func checkButtons(buttons []dialogsapi.MessageButton) error {
	for _, b := range buttons {
		switch {
		case strings.TrimSpace(b.Text) == "":
			return apperr.Invalid("button text is required")
		case (b.Command == "") == (b.Url == ""):
			return apperr.Invalid("button must have either command or url")
		case b.Command != "" && !buttonCommand.MatchString(b.Command):
			return apperr.Invalid("button command must match ^/[a-z0-9_]{1,32}$")
		case b.Url != "" && !buttonURL.MatchString(b.Url):
			return apperr.Invalid("button url must be an http, https or tg link")
		}
	}
	return nil
}

// parseFileIDs читает fileIds, пустой список тоже не nil: в базе столбец not null.
func parseFileIDs(values []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(values))
	for i, v := range values {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, apperr.Invalid("fileIds must contain only uuids")
		}
		ids[i] = id
	}
	return ids, nil
}

func (h *Message) GetMessage(c echo.Context) error {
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

func (h *Message) ListMessages(c echo.Context) error {
	serviceID, err := httpx.QueryUUID(c, "serviceId")
	if err != nil {
		return err
	}
	var dialogID *uuid.UUID
	if c.QueryParam("dialogId") != "" {
		id, err := httpx.QueryUUID(c, "dialogId")
		if err != nil {
			return err
		}
		dialogID = &id
	}
	page, size, err := pageParams(c)
	if err != nil {
		return err
	}
	dto, err := h.svc.List(c.Request().Context(), serviceID, dialogID, page, size)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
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
	var req dialogsapi.MessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	id, err := parseUUID("messageId", req.MessageId)
	if err != nil {
		return err
	}
	dto, err := h.svc.Take(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Message) MarkMessageProcessed(c echo.Context) error {
	id, err := readMessageID(c)
	if err != nil {
		return err
	}
	if err := h.svc.MarkProcessed(c.Request().Context(), id); err != nil {
		return err
	}
	return c.NoContent(http.StatusOK)
}

func readMessageID(c echo.Context) (uuid.UUID, error) {
	var req dialogsapi.MessageRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return uuid.Nil, err
	}
	return parseUUID("messageId", req.MessageId)
}
