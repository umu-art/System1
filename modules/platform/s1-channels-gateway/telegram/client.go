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

// pollSeconds — сколько секунд Telegram держит запрос getUpdates, если новых сообщений нет.
const pollSeconds = 25

// pollMargin — запас сверх pollSeconds, чтобы клиент не обрывал long polling раньше Telegram.
const pollMargin = 10 * time.Second

const pollTimeout = pollSeconds*time.Second + pollMargin

// Bot — бот, которому принадлежит токен.
type Bot struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// ChatPrivate — тип личного чата пользователя с ботом.
const ChatPrivate = "private"

// Update — событие бота, полученное через getUpdates.
type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

// Message — новое сообщение в чате с ботом.
type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Chat      Chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
	// Caption — подпись к файлу сообщения.
	Caption string `json:"caption"`
	// Photo — одна фотография в нескольких размерах, от меньшего к большему.
	Photo    []File `json:"photo"`
	Video    *File  `json:"video"`
	Audio    *File  `json:"audio"`
	Document *File  `json:"document"`
}

// User — пользователь или бот Telegram.
type User struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	LanguageCode string `json:"language_code"`
}

// Chat — чат, в котором пришло сообщение.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// Error — отказ Bot API, кроме неверного токена.
type Error struct {
	Method      string
	Code        int
	Description string
	// RetryAfter — сколько секунд ждать перед повтором, если Telegram ограничил частоту запросов.
	RetryAfter int
}

func (e *Error) Error() string {
	return fmt.Sprintf("telegram %s: error %d: %s", e.Method, e.Code, e.Description)
}

// Client вызывает Bot API Telegram, токен не попадает в возвращаемые ошибки.
type Client struct {
	baseURL string
	http    *http.Client
	poll    *http.Client
	upload  *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpx.NewExternalClient("telegram", timeout, log),
		// getUpdates не пишется в лог: long polling повторяется каждые pollSeconds и без новых сообщений.
		poll:   &http.Client{Timeout: pollTimeout},
		upload: httpx.NewExternalClient("telegram", uploadTimeout, log),
	}
}

type response struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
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

// GetUpdates ждёт новые сообщения и изменения статуса бота начиная с offset и подтверждает все события до него.
func (c *Client) GetUpdates(ctx context.Context, token string, offset int64) ([]Update, error) {
	params := map[string]any{
		"offset":          offset,
		"timeout":         pollSeconds,
		"allowed_updates": []string{"message", "my_chat_member"},
	}
	var updates []Update
	if err := c.do(ctx, c.poll, token, "getUpdates", params, &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

// SendMessage отправляет текст в чат и возвращает ID сообщения в Telegram.
func (c *Client) SendMessage(ctx context.Context, token string, chatID int64, text string) (int64, error) {
	var msg Message
	if err := c.call(ctx, token, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, &msg); err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}

func (c *Client) call(ctx context.Context, token, method string, params, result any) error {
	return c.do(ctx, c.http, token, method, params, result)
}

func (c *Client) do(ctx context.Context, hc *http.Client, token, method string, params, result any) error {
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
	return c.send(hc, req, method, result)
}

// send выполняет запрос к Bot API и разбирает ответ в result.
func (c *Client) send(hc *http.Client, req *http.Request, method string, result any) error {
	resp, err := hc.Do(req)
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
		return &Error{Method: method, Code: r.ErrorCode, Description: r.Description, RetryAfter: r.Parameters.RetryAfter}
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
