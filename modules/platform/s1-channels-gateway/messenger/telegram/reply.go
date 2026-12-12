package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"time"
	"unicode/utf8"

	"system1/platform/s1-channels-gateway/messenger"
)

const (
	maxCaption   = 1024
	maxPhotoSize = 10 << 20
	sendAttempts = 3
)

func (a *Adapter) SendReply(ctx context.Context, token, chatID string, r messenger.Reply) (string, error) {
	sendText := func() (int64, error) { return a.sendText(ctx, token, chatID, r.Text) }
	if len(r.Files) == 0 {
		id, err := a.retry(ctx, sendText)
		return formatID(id), err
	}
	var first int64
	caption := r.Text
	if utf8.RuneCountInString(caption) > maxCaption {
		id, err := a.retry(ctx, sendText)
		if err != nil {
			return "", err
		}
		first, caption = id, ""
	}
	for _, f := range r.Files {
		id, err := a.retry(ctx, func() (int64, error) { return a.sendFile(ctx, token, chatID, f, caption) })
		if err != nil {
			return formatID(first), err
		}
		if first == 0 {
			first = id
		}
		caption = ""
	}
	return formatID(first), nil
}

func (a *Adapter) retry(ctx context.Context, send func() (int64, error)) (int64, error) {
	for attempt := 1; ; attempt++ {
		id, err := send()
		var nr *noResponseError
		if err == nil || !errors.As(err, &nr) || !nr.notSent() || attempt == sendAttempts {
			return id, maybeSent(err)
		}
		select {
		case <-ctx.Done():
			return 0, err
		case <-time.After(a.retryWait):
		}
	}
}

func (a *Adapter) sendText(ctx context.Context, token, chatID, text string) (int64, error) {
	var msg message
	if err := a.call(ctx, token, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, &msg); err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}

func (a *Adapter) sendFile(ctx context.Context, token, chatID string, f messenger.ReplyFile, caption string) (int64, error) {
	kind := f.Kind
	if kind == messenger.KindPhoto && f.Size > maxPhotoSize {
		kind = messenger.KindDocument
	}
	method, err := sendMethod(kind)
	if err != nil {
		return 0, err
	}
	body, err := f.Open(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = body.Close() }()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		_ = pw.CloseWithError(writeFile(mw, chatID, kind, f.Name, caption, body))
	}()
	defer func() { _ = pr.Close() }()
	var msg message
	if err := a.post(ctx, a.upload, token, method, mw.FormDataContentType(), pr, &msg); err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}

func sendMethod(kind messenger.Kind) (string, error) {
	switch kind {
	case messenger.KindPhoto:
		return "sendPhoto", nil
	case messenger.KindVideo:
		return "sendVideo", nil
	case messenger.KindAudio:
		return "sendAudio", nil
	case messenger.KindDocument:
		return "sendDocument", nil
	default:
		return "", fmt.Errorf("telegram: unsupported file kind %q", kind)
	}
}

func writeFile(mw *multipart.Writer, chatID string, kind messenger.Kind, name, caption string, content io.Reader) error {
	if err := mw.WriteField("chat_id", chatID); err != nil {
		return err
	}
	if caption != "" {
		if err := mw.WriteField("caption", caption); err != nil {
			return err
		}
	}
	if name == "" {
		name = string(kind)
	}
	part, err := mw.CreateFormFile(string(kind), name)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, content); err != nil {
		return fmt.Errorf("copy file: %w", err)
	}
	return mw.Close()
}

func formatID(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}
