package max

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/messenger"
)

const APIURL = "https://platform-api2.max.ru"

const (
	timeout       = 10 * time.Second
	uploadTimeout = 4 * time.Minute
	pollMargin    = 10 * time.Second
	retryWait     = time.Second
)

const secretHeader = "X-Max-Bot-Api-Secret"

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
		http:      httpx.NewExternalClient("max", timeout, log),
		upload:    httpx.NewExternalClient("max", uploadTimeout, log),
		poll:      httpx.NewExternalClient("max", 0, log),
		retryWait: retryWait,
	}
}

func (a *Adapter) SecretFromHeader(h http.Header) string {
	return h.Get(secretHeader)
}

func (a *Adapter) GetBot(ctx context.Context, token string) (messenger.Bot, error) {
	var bot struct {
		UserID   int64  `json:"user_id"`
		Username string `json:"username"`
	}
	if err := a.call(ctx, token, http.MethodGet, "/me", nil, nil, &bot); err != nil {
		return messenger.Bot{}, err
	}
	return messenger.Bot{ExternalID: strconv.FormatInt(bot.UserID, 10), Username: bot.Username}, nil
}

func (a *Adapter) SetWebhook(ctx context.Context, token, webhookURL, secret string) error {
	params := map[string]any{
		"url":          webhookURL,
		"update_types": updateTypes,
		"secret":       secret,
	}
	return a.simple(ctx, token, http.MethodPost, "/subscriptions", nil, params)
}

type subscription struct {
	URL string `json:"url"`
}

func (a *Adapter) DeleteWebhook(ctx context.Context, token, webhookURL string) error {
	var r struct {
		Subscriptions []subscription `json:"subscriptions"`
	}
	if err := a.call(ctx, token, http.MethodGet, "/subscriptions", nil, nil, &r); err != nil {
		return err
	}
	if !slices.Contains(r.Subscriptions, subscription{URL: webhookURL}) {
		return nil
	}
	return a.simple(ctx, token, http.MethodDelete, "/subscriptions", url.Values{"url": {webhookURL}}, nil)
}

func (a *Adapter) AnswerCallback(ctx context.Context, token, callbackID string) error {
	return a.simple(ctx, token, http.MethodPost, "/answers", url.Values{"callback_id": {callbackID}}, struct{}{})
}

func (a *Adapter) simple(ctx context.Context, token, method, path string, query url.Values, params any) error {
	var r struct {
		Success bool   `json:"success"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := a.call(ctx, token, method, path, query, params, &r); err != nil {
		return err
	}
	if !r.Success {
		return fmt.Errorf("max %s %s: %s: %s", method, path, r.Code, r.Message)
	}
	return nil
}

func (a *Adapter) DownloadURL(ctx context.Context, token, ref string) (string, error) {
	mid, index, err := parseRef(ref)
	if err != nil {
		return "", err
	}
	var m message
	if err := a.call(ctx, token, http.MethodGet, "/messages/"+url.PathEscape(mid), nil, nil, &m); err != nil {
		return "", err
	}
	if m.Body == nil || index >= len(m.Body.Attachments) || m.Body.Attachments[index].Payload.URL == "" {
		return "", fmt.Errorf("max: message %s has no attachment url at %d", mid, index)
	}
	return m.Body.Attachments[index].Payload.URL, nil
}

func (a *Adapter) call(ctx context.Context, token, method, path string, query url.Values, params, result any) error {
	var body io.Reader
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("max %s %s: %w", method, path, err)
		}
		body = bytes.NewReader(b)
	}
	u := a.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return fmt.Errorf("max %s %s: build request failed", method, path)
	}
	req.Header.Set("Authorization", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return a.do(a.http, req, method+" "+path, result)
}

func (a *Adapter) do(hc *http.Client, req *http.Request, op string, result any) error {
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("max %s: %w", op, messenger.NoResponse(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return &apiError{code: e.Code, err: &messenger.Error{
			Status:  resp.StatusCode,
			Message: fmt.Sprintf("max %s: %s: %s", op, e.Code, e.Message),
		}}
	}
	if result == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("max %s: decode: %w", op, err)
	}
	return nil
}

type apiError struct {
	code string
	err  *messenger.Error
}

func (e *apiError) Error() string { return e.err.Error() }

func (e *apiError) Unwrap() error { return e.err }
