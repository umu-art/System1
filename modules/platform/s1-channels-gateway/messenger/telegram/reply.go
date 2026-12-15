package telegram

import (
	"context"
	"encoding/json"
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

type replyMarkup struct {
	InlineKeyboard [][]inlineButton `json:"inline_keyboard"`
}

type inlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

func keyboard(buttons []messenger.Button) *replyMarkup {
	if len(buttons) == 0 {
		return nil
	}
	m := &replyMarkup{}
	for _, b := range buttons {
		m.InlineKeyboard = append(m.InlineKeyboard, []inlineButton{{Text: b.Text, CallbackData: b.Command, URL: b.URL}})
	}
	return m
}

func (a *Adapter) SendReply(ctx context.Context, token, chatID string, r messenger.Reply) (string, error) {
	markup := keyboard(r.Buttons)
	if len(r.Files) == 0 {
		id, err := a.retry(ctx, func() (int64, error) { return a.sendText(ctx, token, chatID, r.Text, markup) })
		return formatID(id), err
	}
	var first int64
	caption := r.Text
	if utf8.RuneCountInString(caption) > maxCaption {
		id, err := a.retry(ctx, func() (int64, error) { return a.sendText(ctx, token, chatID, r.Text, nil) })
		if err != nil {
			return "", err
		}
		first, caption = id, ""
	}
	for i, f := range r.Files {
		var m *replyMarkup
		if i == len(r.Files)-1 {
			m = markup
		}
		id, err := a.retry(ctx, func() (int64, error) { return a.sendFile(ctx, token, chatID, f, caption, m) })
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
		if err == nil || !messenger.NotSent(err) || attempt == sendAttempts {
			return id, messenger.MaybeSent(err)
		}
		select {
		case <-ctx.Done():
			return 0, err
		case <-time.After(a.retryWait):
		}
	}
}

func (a *Adapter) sendText(ctx context.Context, token, chatID, text string, markup *replyMarkup) (int64, error) {
	params := map[string]any{"chat_id": chatID, "text": text}
	if markup != nil {
		params["reply_markup"] = markup
	}
	var msg message
	if err := a.call(ctx, token, "sendMessage", params, &msg); err != nil {
		return 0, err
	}
	return msg.MessageID, nil
}

func (a *Adapter) sendFile(ctx context.Context, token, chatID string, f messenger.ReplyFile, caption string, markup *replyMarkup) (int64, error) {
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
		_ = pw.CloseWithError(writeFile(mw, chatID, kind, f.Name, caption, markup, body))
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

func writeFile(mw *multipart.Writer, chatID string, kind messenger.Kind, name, caption string, markup *replyMarkup, content io.Reader) error {
	if err := mw.WriteField("chat_id", chatID); err != nil {
		return err
	}
	if caption != "" {
		if err := mw.WriteField("caption", caption); err != nil {
			return err
		}
	}
	if markup != nil {
		b, err := json.Marshal(markup)
		if err != nil {
			return err
		}
		if err := mw.WriteField("reply_markup", string(b)); err != nil {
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
