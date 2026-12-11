package files

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const timeout = 3 * time.Second

// streamTimeout — сколько файловый сервис может держать скачивание или отдачу файла: UPLOAD_QUEUE_TIMEOUT + STREAM_TIMEOUT.
const streamTimeout = 10 * time.Minute

// Client вызывает файловый сервис по HTTP.
type Client struct {
	baseURL string
	http    *http.Client
	stream  *http.Client
}

func New(baseURL string, log *slog.Logger) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpx.NewClient("files", timeout, log),
		stream:  httpx.NewClient("files", streamTimeout, log),
	}
}

// ImportFile скачивает файл диалога по ссылке в файловый сервис.
func (c *Client) ImportFile(ctx context.Context, req filesapi.ImportFileRequest) (filesapi.FileDto, error) {
	const op = "import file"
	body, err := json.Marshal(req)
	if err != nil {
		return filesapi.FileDto{}, fmt.Errorf("%s: %w", op, err)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/files/file/import", bytes.NewReader(body))
	if err != nil {
		return filesapi.FileDto{}, fmt.Errorf("%s: %w", op, err)
	}
	r.Header.Set("Content-Type", "application/json")
	var dto filesapi.FileDto
	if err := c.do(c.stream, r, op, http.StatusCreated, &dto); err != nil {
		return filesapi.FileDto{}, err
	}
	return dto, nil
}

// GetFile возвращает данные файла сервиса без содержимого.
func (c *Client) GetFile(ctx context.Context, id, serviceID uuid.UUID) (filesapi.FileDto, error) {
	const op = "get file"
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.fileURL("/api/files/file", id, serviceID), nil)
	if err != nil {
		return filesapi.FileDto{}, fmt.Errorf("%s: %w", op, err)
	}
	var dto filesapi.FileDto
	if err := c.do(c.http, r, op, http.StatusOK, &dto); err != nil {
		return filesapi.FileDto{}, err
	}
	return dto, nil
}

// GetFileContent начинает отдачу содержимого файла, тело закрывает вызывающий.
func (c *Client) GetFileContent(ctx context.Context, id, serviceID uuid.UUID) (io.ReadCloser, error) {
	const op = "get file content"
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, c.fileURL("/api/files/file/content", id, serviceID), nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	resp, err := c.stream.Do(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, statusError(op, resp.StatusCode)
	}
	return resp.Body, nil
}

func (c *Client) fileURL(path string, id, serviceID uuid.UUID) string {
	return c.baseURL + path + "?" + url.Values{"id": {id.String()}, "serviceId": {serviceID.String()}}.Encode()
}

// do выполняет запрос и, если пришёл статус want, разбирает ответ в resp.
func (c *Client) do(hc *http.Client, r *http.Request, op string, want int, resp any) error {
	res, err := hc.Do(r)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != want {
		return statusError(op, res.StatusCode)
	}
	if err := json.NewDecoder(res.Body).Decode(resp); err != nil {
		return fmt.Errorf("%s: decode: %w", op, err)
	}
	return nil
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
	case status >= http.StatusBadRequest && status < http.StatusInternalServerError:
		return apperr.Invalid(msg)
	case status == http.StatusNotImplemented:
		return &apperr.Error{Kind: apperr.KindNotImplemented, Message: msg}
	default:
		return fmt.Errorf("%s: unexpected status %d", op, status)
	}
}
