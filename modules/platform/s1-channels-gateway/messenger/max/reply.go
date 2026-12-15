package max

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

const (
	maxAttachments   = 12
	sendAttempts     = 3
	notReadyAttempts = 5
	codeNotReady     = "attachment.not.ready"
	uploadFormField  = "data"
)

type attachmentRequest struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type keyboardPayload struct {
	Buttons [][]keyboardButton `json:"buttons"`
}

type keyboardButton struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Payload string `json:"payload,omitempty"`
	URL     string `json:"url,omitempty"`
}

type uploadPayload struct {
	Token  string          `json:"token,omitempty"`
	Photos json.RawMessage `json:"photos,omitempty"`
}

type newMessage struct {
	Text        string              `json:"text,omitempty"`
	Attachments []attachmentRequest `json:"attachments,omitempty"`
}

func (a *Adapter) SendReply(ctx context.Context, token, chatID string, r messenger.Reply) (string, error) {
	var first string
	text := r.Text
	all := groups(r.Files, len(r.Buttons) > 0)
	for i, group := range all {
		var kb *attachmentRequest
		if i == len(all)-1 {
			kb = keyboard(r.Buttons)
		}
		id, err := a.sendMessage(ctx, token, chatID, text, group, kb)
		if err != nil {
			return first, err
		}
		if first == "" {
			first = id
		}
		text = ""
	}
	return first, nil
}

func keyboard(buttons []messenger.Button) *attachmentRequest {
	if len(buttons) == 0 {
		return nil
	}
	var p keyboardPayload
	for _, b := range buttons {
		kb := keyboardButton{Type: "callback", Text: b.Text, Payload: b.Command}
		if b.URL != "" {
			kb = keyboardButton{Type: "link", Text: b.Text, URL: b.URL}
		}
		p.Buttons = append(p.Buttons, []keyboardButton{kb})
	}
	return &attachmentRequest{Type: "inline_keyboard", Payload: p}
}

func groups(files []messenger.ReplyFile, keyboard bool) [][]messenger.ReplyFile {
	var out [][]messenger.ReplyFile
	for _, f := range files {
		last := len(out) - 1
		if last >= 0 && media(f.Kind) && media(out[last][0].Kind) && len(out[last]) < maxAttachments {
			out[last] = append(out[last], f)
			continue
		}
		out = append(out, []messenger.ReplyFile{f})
	}
	if len(out) == 0 {
		return [][]messenger.ReplyFile{nil}
	}
	if last := out[len(out)-1]; keyboard && len(last) == maxAttachments {
		out[len(out)-1] = last[:maxAttachments-1]
		out = append(out, last[maxAttachments-1:])
	}
	return out
}

func media(kind messenger.Kind) bool {
	return kind == messenger.KindPhoto || kind == messenger.KindVideo
}

func (a *Adapter) sendMessage(ctx context.Context, token, chatID, text string, files []messenger.ReplyFile, kb *attachmentRequest) (string, error) {
	msg := newMessage{Text: text}
	for _, f := range files {
		att, err := a.uploadFile(ctx, token, f)
		if err != nil {
			return "", err
		}
		msg.Attachments = append(msg.Attachments, att)
	}
	if kb != nil {
		msg.Attachments = append(msg.Attachments, *kb)
	}
	var sent struct {
		Message struct {
			Body struct {
				Mid string `json:"mid"`
			} `json:"body"`
		} `json:"message"`
	}
	err := a.retry(ctx, func() error {
		return messenger.MaybeSent(a.call(ctx, token, http.MethodPost, "/messages", url.Values{"chat_id": {chatID}}, msg, &sent))
	})
	if err != nil {
		return "", err
	}
	return sent.Message.Body.Mid, nil
}

func (a *Adapter) uploadFile(ctx context.Context, token string, f messenger.ReplyFile) (attachmentRequest, error) {
	typ, err := uploadType(f.Kind)
	if err != nil {
		return attachmentRequest{}, err
	}
	var p uploadPayload
	err = a.retry(ctx, func() error {
		var err error
		p, err = a.uploadOnce(ctx, token, typ, f)
		return err
	})
	return attachmentRequest{Type: typ, Payload: p}, err
}

func (a *Adapter) uploadOnce(ctx context.Context, token, typ string, f messenger.ReplyFile) (uploadPayload, error) {
	var endpoint struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if err := a.call(ctx, token, http.MethodPost, "/uploads", url.Values{"type": {typ}}, nil, &endpoint); err != nil {
		return uploadPayload{}, err
	}
	content, err := f.Open(ctx)
	if err != nil {
		return uploadPayload{}, err
	}
	defer func() { _ = content.Close() }()

	p := uploadPayload{Token: endpoint.Token}
	var result any
	if p.Token == "" {
		result = &p
	}
	name := f.Name
	if name == "" {
		name = string(f.Kind)
	}
	if err := a.postFile(ctx, endpoint.URL, name, f.Size, content, result); err != nil {
		return uploadPayload{}, err
	}
	return p, nil
}

func (a *Adapter) postFile(ctx context.Context, uploadURL, name string, size int64, content io.Reader, result any) error {
	var head bytes.Buffer
	mw := multipart.NewWriter(&head)
	if _, err := mw.CreateFormFile(uploadFormField, name); err != nil {
		return fmt.Errorf("max upload: %w", err)
	}
	tail := "\r\n--" + mw.Boundary() + "--\r\n"
	length := int64(head.Len()) + size + int64(len(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, io.MultiReader(&head, content, strings.NewReader(tail)))
	if err != nil {
		return errors.New("max upload: build request failed")
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return a.do(a.upload, req, "upload", result)
}

func uploadType(kind messenger.Kind) (string, error) {
	switch kind {
	case messenger.KindPhoto:
		return "image", nil
	case messenger.KindVideo:
		return "video", nil
	case messenger.KindAudio:
		return "audio", nil
	case messenger.KindDocument:
		return "file", nil
	default:
		return "", fmt.Errorf("max: unsupported file kind %q", kind)
	}
}

func (a *Adapter) retry(ctx context.Context, send func() error) error {
	wait := a.retryWait
	for attempt := 1; ; attempt++ {
		err := send()
		if err == nil || attempt >= attempts(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
		wait *= 2
	}
}

func attempts(err error) int {
	var nr *messenger.NoResponseError
	var ae *apiError
	switch {
	case errors.Is(err, messenger.ErrMaybeSent):
		return 1
	case errors.As(err, &ae) && ae.code == codeNotReady:
		return notReadyAttempts
	case errors.As(err, &nr):
		return sendAttempts
	}
	return 1
}
