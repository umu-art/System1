package telegram

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// uploadTimeout — сколько бот может отправлять один файл, столько же файловый сервис может отдавать его содержимое.
const uploadTimeout = 10 * time.Minute

// Виды файлов, которые умеет отправлять бот.
const (
	FilePhoto    = "photo"
	FileVideo    = "video"
	FileAudio    = "audio"
	FileDocument = "document"
)

// OutFile — файл, который бот отправляет в чат, Body читается один раз.
type OutFile struct {
	Kind     string
	Name     string
	MimeType string
	Body     io.Reader
}

// SendFile отправляет файл в чат потоком, с подписью caption, если она не пустая, и возвращает ID сообщения в Telegram.
func (c *Client) SendFile(ctx context.Context, token string, chatID int64, f OutFile, caption string) (int64, error) {
	method, err := sendMethod(f.Kind)
	if err != nil {
		return 0, err
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		_ = pw.CloseWithError(writeFile(mw, chatID, f, caption))
	}()
	u := c.baseURL + "/bot" + url.PathEscape(token) + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, pr)
	if err != nil {
		_ = pr.Close()
		return 0, fmt.Errorf("telegram %s: build request failed", method)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var msg Message
	if err := c.send(c.upload, req, method, &msg); err != nil {
		_ = pr.Close()
		return 0, err
	}
	return msg.MessageID, nil
}

// sendMethod — метод Bot API для вида файла, поле файла в запросе называется так же, как вид.
func sendMethod(kind string) (string, error) {
	switch kind {
	case FilePhoto:
		return "sendPhoto", nil
	case FileVideo:
		return "sendVideo", nil
	case FileAudio:
		return "sendAudio", nil
	case FileDocument:
		return "sendDocument", nil
	default:
		return "", fmt.Errorf("telegram: unsupported file kind %q", kind)
	}
}

// writeFile пишет поля запроса и содержимое файла в multipart.
func writeFile(mw *multipart.Writer, chatID int64, f OutFile, caption string) error {
	if err := mw.WriteField("chat_id", strconv.FormatInt(chatID, 10)); err != nil {
		return err
	}
	if caption != "" {
		if err := mw.WriteField("caption", caption); err != nil {
			return err
		}
	}
	name := f.Name
	if name == "" {
		name = f.Kind
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, f.Kind, strings.ReplaceAll(name, `"`, "")))
	if f.MimeType != "" {
		h.Set("Content-Type", f.MimeType)
	}
	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, f.Body); err != nil {
		return fmt.Errorf("copy file: %w", err)
	}
	return mw.Close()
}
