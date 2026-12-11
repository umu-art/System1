package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

// APIURL — адрес Bot API Telegram.
const APIURL = "https://api.telegram.org"

const timeout = 10 * time.Second

// Bot — бот, которому принадлежит токен.
type Bot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// Error — отказ Bot API, кроме неверного токена.
type Error struct {
	Method      string
	Code        int
	Description string
}

func (e *Error) Error() string {
	return fmt.Sprintf("telegram %s: error %d: %s", e.Method, e.Code, e.Description)
}

// Client вызывает Bot API Telegram, токен не попадает в возвращаемые ошибки.
type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpx.NewExternalClient("telegram", timeout, log),
	}
}

type response struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
}

// GetMe проверяет токен и возвращает бота, неверный токен даёт apperr.Invalid.
func (c *Client) GetMe(ctx context.Context, token string) (Bot, error) {
	var bot Bot
	if err := c.call(ctx, token, "getMe", nil, &bot); err != nil {
		return Bot{}, err
	}
	return bot, nil
}

// DeleteWebhook отключает webhook бота и сохраняет ещё не полученные сообщения.
func (c *Client) DeleteWebhook(ctx context.Context, token string) error {
	return c.call(ctx, token, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
}

func (c *Client) call(ctx context.Context, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	u := c.baseURL + "/bot" + url.PathEscape(token) + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram %s: build request failed", method)
	}
	req.Header.Set("Content-Type", "application/json")
	return c.send(req, method, result)
}

// send выполняет запрос к Bot API и разбирает ответ в result.
func (c *Client) send(req *http.Request, method string, result any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()

	var r response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return fmt.Errorf("telegram %s: status %d: decode: %w", method, resp.StatusCode, err)
	}
	switch {
	case r.OK:
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(r.Result, result); err != nil {
			return fmt.Errorf("telegram %s: decode result: %w", method, err)
		}
		return nil
	case r.ErrorCode == http.StatusUnauthorized || r.ErrorCode == http.StatusNotFound:
		return apperr.Invalid("invalid token")
	default:
		return &Error{Method: method, Code: r.ErrorCode, Description: r.Description}
	}
}

// withoutURL убирает из ошибки HTTP-клиента адрес запроса, в котором есть токен.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
