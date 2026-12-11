package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/messenger"
)

// APIURL — адрес Bot API Telegram.
const APIURL = "https://api.telegram.org"

const (
	timeout = 10 * time.Second
	// uploadTimeout — сколько бот может отправлять один файл, столько же файловый сервис может отдавать его содержимое.
	uploadTimeout = 10 * time.Minute
	// retryWait — пауза перед повтором отправки после сетевой ошибки.
	retryWait = time.Second
)

const secretHeader = "X-Telegram-Bot-Api-Secret-Token"

// Adapter работает с Bot API Telegram, токен не попадает в возвращаемые ошибки.
type Adapter struct {
	baseURL   string
	http      *http.Client
	upload    *http.Client
	retryWait time.Duration
}

func New(baseURL string, log *slog.Logger) *Adapter {
	return &Adapter{
		baseURL:   strings.TrimRight(baseURL, "/"),
		http:      httpx.NewExternalClient("telegram", timeout, log),
		upload:    httpx.NewExternalClient("telegram", uploadTimeout, log),
		retryWait: retryWait,
	}
}

func (a *Adapter) SecretFromHeader(h http.Header) string {
	return h.Get(secretHeader)
}

func (a *Adapter) GetBot(ctx context.Context, token string) (messenger.Bot, error) {
	var bot struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	if err := a.call(ctx, token, "getMe", struct{}{}, &bot); err != nil {
		return messenger.Bot{}, err
	}
	return messenger.Bot{ExternalID: strconv.FormatInt(bot.ID, 10), Username: bot.Username}, nil
}

func (a *Adapter) SetWebhook(ctx context.Context, token, webhookURL, secret string) error {
	params := map[string]any{
		"url":             webhookURL,
		"secret_token":    secret,
		"allowed_updates": []string{"message"},
	}
	return a.call(ctx, token, "setWebhook", params, nil)
}

// DeleteWebhook отключает webhook бота, url не нужен: у бота Telegram один webhook.
func (a *Adapter) DeleteWebhook(ctx context.Context, token, _ string) error {
	return a.call(ctx, token, "deleteWebhook", struct{}{}, nil)
}

// DownloadURL возвращает ссылку на файл, в ссылке есть токен бота.
func (a *Adapter) DownloadURL(ctx context.Context, token, ref string) (string, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := a.call(ctx, token, "getFile", map[string]any{"file_id": ref}, &f); err != nil {
		return "", err
	}
	return a.baseURL + "/file/bot" + url.PathEscape(token) + "/" + f.FilePath, nil
}

// call вызывает метод Bot API с параметрами в JSON.
func (a *Adapter) call(ctx context.Context, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	return a.post(ctx, a.http, token, method, "application/json", bytes.NewReader(body), result)
}

// post отправляет запрос к методу Bot API и разбирает result из ответа, отказ Telegram возвращается как *messenger.Error.
func (a *Adapter) post(ctx context.Context, hc *http.Client, token, method, contentType string, body io.Reader, result any) error {
	u := a.baseURL + "/bot" + url.PathEscape(token) + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return fmt.Errorf("telegram %s: build request failed", method)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, &noResponseError{err: withoutURL(err)})
	}
	defer func() { _ = resp.Body.Close() }()

	var r struct {
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode != http.StatusOK {
		return &messenger.Error{Status: resp.StatusCode, Message: fmt.Sprintf("telegram %s: %s", method, r.Description)}
	}
	if decodeErr != nil {
		return fmt.Errorf("telegram %s: decode: %w", method, decodeErr)
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(r.Result, result); err != nil {
		return fmt.Errorf("telegram %s: decode result: %w", method, err)
	}
	return nil
}

// noResponseError — Telegram не ответил: сеть недоступна, соединение оборвалось или вышел таймаут.
type noResponseError struct {
	err error
}

func (e *noResponseError) Error() string { return e.err.Error() }

func (e *noResponseError) Unwrap() error { return e.err }

// withoutURL убирает из ошибки HTTP-клиента адрес запроса, в котором есть токен.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
