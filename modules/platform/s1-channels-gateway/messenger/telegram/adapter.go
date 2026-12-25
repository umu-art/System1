package telegram

import (
	"bytes"
	"context"
	"encoding/json"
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

const APIURL = "https://api.telegram.org"

const (
	timeout       = 10 * time.Second
	uploadTimeout = 4 * time.Minute
	pollMargin    = 10 * time.Second
	retryWait     = time.Second
)

const secretHeader = "X-Telegram-Bot-Api-Secret-Token"

const botBlockedDescription = "bot was blocked by the user"

var allowedUpdates = []string{"message", "callback_query", "my_chat_member"}

type Adapter struct {
	baseURL   string
	http      *http.Client
	upload    *http.Client
	poll      *http.Client
	retryWait time.Duration
}

func New(baseURL string, log *slog.Logger) *Adapter {
	return &Adapter{
		baseURL:   strings.TrimRight(baseURL, "/"),
		http:      httpx.NewExternalClient("telegram", timeout, log),
		upload:    httpx.NewExternalClient("telegram", uploadTimeout, log),
		poll:      httpx.NewExternalClient("telegram", 0, log),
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
		"allowed_updates": allowedUpdates,
	}
	return a.call(ctx, token, "setWebhook", params, nil)
}

func (a *Adapter) DeleteWebhook(ctx context.Context, token, _ string) error {
	return a.call(ctx, token, "deleteWebhook", struct{}{}, nil)
}

func (a *Adapter) AnswerCallback(ctx context.Context, token, callbackID string) error {
	return a.call(ctx, token, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID}, nil)
}

func (a *Adapter) DownloadURL(ctx context.Context, token, ref string) (string, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := a.call(ctx, token, "getFile", map[string]any{"file_id": ref}, &f); err != nil {
		return "", err
	}
	return a.baseURL + "/file/bot" + url.PathEscape(token) + "/" + f.FilePath, nil
}

func (a *Adapter) call(ctx context.Context, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	return a.post(ctx, a.http, token, method, "application/json", bytes.NewReader(body), result)
}

func (a *Adapter) post(ctx context.Context, hc *http.Client, token, method, contentType string, body io.Reader, result any) error {
	u := a.baseURL + "/bot" + url.PathEscape(token) + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, body)
	if err != nil {
		return fmt.Errorf("telegram %s: build request failed", method)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, messenger.NoResponse(err))
	}
	defer func() { _ = resp.Body.Close() }()

	var r struct {
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode != http.StatusOK {
		err := &messenger.Error{
			Status:     resp.StatusCode,
			Message:    fmt.Sprintf("telegram %s: %s", method, r.Description),
			RetryAfter: time.Duration(r.Parameters.RetryAfter) * time.Second,
		}
		if resp.StatusCode == http.StatusForbidden && strings.Contains(r.Description, botBlockedDescription) {
			return fmt.Errorf("%w: %w", messenger.ErrClientBlockedBot, err)
		}
		return err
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
