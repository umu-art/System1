package dialogs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const timeout = 3 * time.Second

// Client вызывает сервис диалогов по HTTP.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpx.NewClient("dialogs", timeout, log)}
}

// RemoveDialogs мягко удаляет диалоги, повторный вызов с теми же id безопасен.
func (c *Client) RemoveDialogs(ctx context.Context, ids []uuid.UUID) error {
	req := dialogsapi.RemoveDialogsRequest{DialogIds: make([]string, len(ids))}
	for i, id := range ids {
		req.DialogIds[i] = id.String()
	}
	status, err := c.sendJSON(ctx, http.MethodPost, "/internal/dialogs/dialog/remove-batch", req, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("remove dialogs: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("remove dialogs: unexpected status %d", status)
	}
	return nil
}

// CreateClient заводит клиента в сервисе диалогов.
func (c *Client) CreateClient(ctx context.Context, req dialogsapi.CreateClientRequest) (dialogsapi.ClientDto, error) {
	var dto dialogsapi.ClientDto
	if err := c.sendJSONAndCheckStatus(ctx, http.MethodPost, "create client", "/internal/dialogs/client", req, http.StatusCreated, &dto); err != nil {
		return dialogsapi.ClientDto{}, err
	}
	return dto, nil
}

func (c *Client) UpdateClient(ctx context.Context, req dialogsapi.UpdateClientRequest) error {
	return c.sendJSONAndCheckStatus(ctx, http.MethodPut, "update client", "/internal/dialogs/client", req, http.StatusOK, nil)
}

// CreateDialog создаёт личный диалог клиента с сервисом или возвращает уже существующий.
func (c *Client) CreateDialog(ctx context.Context, req dialogsapi.CreateDialogRequest) (dialogsapi.DialogDto, error) {
	var dto dialogsapi.DialogDto
	if err := c.sendJSONAndCheckStatus(ctx, http.MethodPost, "create dialog", "/internal/dialogs/dialog", req, http.StatusCreated, &dto); err != nil {
		return dialogsapi.DialogDto{}, err
	}
	return dto, nil
}

// CreateMessage сохраняет сообщение, повтор с тем же externalId не создаёт второе.
func (c *Client) CreateMessage(ctx context.Context, req dialogsapi.CreateMessageRequest) error {
	return c.sendJSONAndCheckStatus(ctx, http.MethodPost, "create message", "/internal/dialogs/message", req, http.StatusCreated, nil)
}

// ReportMessageDelivery сохраняет результат отправки ответа, повтор перезаписывает его.
func (c *Client) ReportMessageDelivery(ctx context.Context, req dialogsapi.MessageDeliveryRequest) error {
	return c.sendJSONAndCheckStatus(ctx, http.MethodPost, "report message delivery", "/internal/dialogs/message/delivery", req, http.StatusOK, nil)
}

func (c *Client) MarkDialogClientBlocked(ctx context.Context, dialogID uuid.UUID) error {
	req := dialogsapi.DialogRequest{DialogId: dialogID.String()}
	return c.sendJSONAndCheckStatus(ctx, http.MethodPost, "mark dialog client blocked", "/internal/dialogs/dialog/client-blocked", req, http.StatusOK, nil)
}

func (c *Client) MarkDialogClientUnblocked(ctx context.Context, dialogID uuid.UUID) error {
	req := dialogsapi.DialogRequest{DialogId: dialogID.String()}
	return c.sendJSONAndCheckStatus(ctx, http.MethodPost, "mark dialog client unblocked", "/internal/dialogs/dialog/client-unblocked", req, http.StatusOK, nil)
}

func (c *Client) sendJSONAndCheckStatus(ctx context.Context, method, op, path string, req any, want int, resp any) error {
	status, err := c.sendJSON(ctx, method, path, req, want, resp)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if status != want {
		return statusError(op, status)
	}
	return nil
}

// sendJSON отправляет JSON и, если пришёл статус want, разбирает ответ в resp.
func (c *Client) sendJSON(ctx context.Context, method, path string, req any, want int, resp any) (int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return 0, err
	}
	r, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	r.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(r)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == want && resp != nil {
		if err := json.NewDecoder(res.Body).Decode(resp); err != nil {
			return 0, fmt.Errorf("decode: %w", err)
		}
	}
	return res.StatusCode, nil
}

// statusError делает apperr из ответов 4xx, кроме 408 и 429, и 501: повтор того же запроса их не исправит.
func statusError(op string, status int) error {
	msg := fmt.Sprintf("%s: status %d", op, status)
	switch {
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests:
		return fmt.Errorf("%s: unexpected status %d", op, status)
	case status == http.StatusNotFound:
		return apperr.NotFound(msg)
	case status == http.StatusUnprocessableEntity:
		return apperr.Unprocessable(msg)
	case status == http.StatusNotImplemented:
		return &apperr.Error{Kind: apperr.KindNotImplemented, Message: msg}
	case status >= http.StatusBadRequest && status < http.StatusInternalServerError:
		return apperr.Invalid(msg)
	default:
		return fmt.Errorf("%s: unexpected status %d", op, status)
	}
}
