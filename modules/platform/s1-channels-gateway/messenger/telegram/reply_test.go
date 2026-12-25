package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

const token = "123456789:secret-token"

type call struct {
	Method  string
	ChatID  string
	Text    string
	Caption string
	File    string
	Markup  string
}

type fakeAPI struct {
	calls []call
	fail  map[int]int
}

func newFakeAPI(t *testing.T) (*fakeAPI, *Adapter) {
	t.Helper()
	f := &fakeAPI{fail: map[int]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, New(srv.URL, testutil.DiscardLog())
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := call{Method: path.Base(r.URL.Path)}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		_ = r.ParseMultipartForm(1 << 20)
		c.ChatID, c.Caption, c.Markup = r.FormValue("chat_id"), r.FormValue("caption"), r.FormValue("reply_markup")
		for field, files := range r.MultipartForm.File {
			body, _ := files[0].Open()
			content, _ := io.ReadAll(body)
			c.File = field + ":" + string(content)
		}
	} else {
		var p struct {
			ChatID      string          `json:"chat_id"`
			Text        string          `json:"text"`
			ReplyMarkup json.RawMessage `json:"reply_markup"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		c.ChatID, c.Text, c.Markup = p.ChatID, p.Text, string(p.ReplyMarkup)
	}
	f.calls = append(f.calls, c)
	n := len(f.calls)
	if status, ok := f.fail[n]; ok {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":"failed"}`, status)
		return
	}
	_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, 100+n)
}

func replyFile(kind messenger.Kind, content string) messenger.ReplyFile {
	return messenger.ReplyFile{
		Kind: kind,
		Name: "f",
		Size: int64(len(content)),
		Open: func(context.Context) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil },
	}
}

func TestSendReplyTextOnly(t *testing.T) {
	api, a := newFakeAPI(t)

	id, err := a.SendReply(t.Context(), token, "42", messenger.Reply{Text: "hi"})

	require.NoError(t, err)
	require.Equal(t, "101", id)
	require.Equal(t, []call{{Method: "sendMessage", ChatID: "42", Text: "hi"}}, api.calls)
}

var buttons = []messenger.Button{{Text: "Да", Command: "/yes"}, {Text: "Сайт", URL: "https://example.com"}}

const markup = `{"inline_keyboard":[[{"text":"Да","callback_data":"/yes"}],[{"text":"Сайт","url":"https://example.com"}]]}`

func TestSendReplyTextWithButtons(t *testing.T) {
	api, a := newFakeAPI(t)

	id, err := a.SendReply(t.Context(), token, "42", messenger.Reply{Text: "hi", Buttons: buttons})

	require.NoError(t, err)
	require.Equal(t, "101", id)
	require.Equal(t, []call{{Method: "sendMessage", ChatID: "42", Text: "hi", Markup: markup}}, api.calls)
}

func TestSendReplyFileWithButtons(t *testing.T) {
	api, a := newFakeAPI(t)
	r := messenger.Reply{Text: "look", Files: []messenger.ReplyFile{replyFile(messenger.KindPhoto, "p")}, Buttons: buttons}

	_, err := a.SendReply(t.Context(), token, "42", r)

	require.NoError(t, err)
	require.Equal(t, []call{{Method: "sendPhoto", ChatID: "42", Caption: "look", File: "photo:p", Markup: markup}}, api.calls)
}

func TestSendReplyButtonsOnLastMessage(t *testing.T) {
	api, a := newFakeAPI(t)
	text := strings.Repeat("я", maxCaption+1)
	r := messenger.Reply{Text: text, Files: []messenger.ReplyFile{replyFile(messenger.KindPhoto, "p"), replyFile(messenger.KindDocument, "d")}, Buttons: buttons}

	_, err := a.SendReply(t.Context(), token, "42", r)

	require.NoError(t, err)
	require.Equal(t, []call{
		{Method: "sendMessage", ChatID: "42", Text: text},
		{Method: "sendPhoto", ChatID: "42", File: "photo:p"},
		{Method: "sendDocument", ChatID: "42", File: "document:d", Markup: markup},
	}, api.calls)
}

func TestSendReplyCaptionOnFirstFile(t *testing.T) {
	api, a := newFakeAPI(t)
	r := messenger.Reply{Text: "look", Files: []messenger.ReplyFile{replyFile(messenger.KindPhoto, "p"), replyFile(messenger.KindDocument, "d")}}

	id, err := a.SendReply(t.Context(), token, "42", r)

	require.NoError(t, err)
	require.Equal(t, "101", id)
	require.Equal(t, []call{
		{Method: "sendPhoto", ChatID: "42", Caption: "look", File: "photo:p"},
		{Method: "sendDocument", ChatID: "42", File: "document:d"},
	}, api.calls)
}

func TestSendReplyLongTextFirst(t *testing.T) {
	api, a := newFakeAPI(t)
	text := strings.Repeat("я", maxCaption+1)
	r := messenger.Reply{Text: text, Files: []messenger.ReplyFile{replyFile(messenger.KindVideo, "v")}}

	id, err := a.SendReply(t.Context(), token, "42", r)

	require.NoError(t, err)
	require.Equal(t, "101", id)
	require.Equal(t, []call{
		{Method: "sendMessage", ChatID: "42", Text: text},
		{Method: "sendVideo", ChatID: "42", File: "video:v"},
	}, api.calls)
}

func TestSendReplyLargePhotoAsDocument(t *testing.T) {
	api, a := newFakeAPI(t)
	f := replyFile(messenger.KindPhoto, "p")
	f.Size = maxPhotoSize + 1

	_, err := a.SendReply(t.Context(), token, "42", messenger.Reply{Files: []messenger.ReplyFile{f}})

	require.NoError(t, err)
	require.Equal(t, []call{{Method: "sendDocument", ChatID: "42", File: "document:p"}}, api.calls)
}

func TestSendReplyStopsOnRefusal(t *testing.T) {
	api, a := newFakeAPI(t)
	api.fail[1] = http.StatusForbidden
	r := messenger.Reply{Files: []messenger.ReplyFile{replyFile(messenger.KindAudio, "a"), replyFile(messenger.KindAudio, "b")}}

	_, err := a.SendReply(t.Context(), token, "42", r)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusForbidden, pe.Status)
	require.Len(t, api.calls, 1)
	require.NotContains(t, err.Error(), token)
}

func TestSendReplyForbidden(t *testing.T) {
	for description, blocked := range map[string]bool{
		"Forbidden: bot was blocked by the user":                 true,
		"Forbidden: user is deactivated":                         false,
		"Forbidden: bot can't initiate conversation with a user": false,
	} {
		t.Run(description, func(t *testing.T) {
			a := server(t, http.StatusForbidden, fmt.Sprintf(`{"ok":false,"error_code":403,"description":%q}`, description), nil)

			_, err := a.SendReply(t.Context(), token, "42", messenger.Reply{Text: "hi"})

			require.Equal(t, blocked, errors.Is(err, messenger.ErrClientBlockedBot))
			var pe *messenger.Error
			require.ErrorAs(t, err, &pe)
			require.Equal(t, http.StatusForbidden, pe.Status)
		})
	}
}

func TestSendReplyDoesNotResendWhenResponseLost(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	}))
	t.Cleanup(srv.Close)
	a := New(srv.URL, testutil.DiscardLog())
	a.retryWait = 0

	_, err := a.SendReply(t.Context(), token, "42", messenger.Reply{Text: "hi"})

	require.ErrorIs(t, err, messenger.ErrMaybeSent)
	require.Equal(t, 1, calls)
}
