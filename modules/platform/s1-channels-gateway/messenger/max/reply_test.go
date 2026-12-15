package max

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

type sentMessage struct {
	ChatID      string
	Text        string
	Attachments []string
}

type fakeAPI struct {
	t        *testing.T
	url      string
	uploads  []string
	messages []sentMessage
	notReady int
	fail     int
}

func newFakeAPI(t *testing.T) (*fakeAPI, *Adapter) {
	t.Helper()
	f := &fakeAPI{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	f.url = srv.URL
	a := New(srv.URL, testutil.DiscardLog())
	a.retryWait = time.Millisecond
	return f, a
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/uploads":
		require.Equal(f.t, token, r.Header.Get("Authorization"))
		typ := r.URL.Query().Get("type")
		n := len(f.uploads) + 1
		f.uploads = append(f.uploads, typ)
		var mediaToken string
		if typ == "video" || typ == "audio" {
			mediaToken = fmt.Sprintf(`,"token":"%s-%d"`, typ, n)
		}
		_, _ = fmt.Fprintf(w, `{"url":"%s/upload/%s/%d"%s}`, f.url, typ, n, mediaToken)
	case strings.HasPrefix(r.URL.Path, "/upload/"):
		f.receiveFile(w, r)
	case r.URL.Path == "/messages":
		f.receiveMessage(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeAPI) receiveFile(w http.ResponseWriter, r *http.Request) {
	require.Empty(f.t, r.Header.Get("Authorization"))
	require.Positive(f.t, r.ContentLength)
	file, header, err := r.FormFile("data")
	require.NoError(f.t, err)
	content, _ := io.ReadAll(file)
	parts := strings.Split(r.URL.Path, "/")
	typ, n := parts[2], parts[3]
	f.uploads[len(f.uploads)-1] += ":" + header.Filename + ":" + string(content)
	switch typ {
	case "image":
		_, _ = fmt.Fprintf(w, `{"photos":{"p%s":{"token":"image-%s"}}}`, n, n)
	case "file":
		_, _ = fmt.Fprintf(w, `{"token":"file-%s"}`, n)
	}
}

func (f *fakeAPI) receiveMessage(w http.ResponseWriter, r *http.Request) {
	require.Equal(f.t, token, r.Header.Get("Authorization"))
	if f.notReady > 0 {
		f.notReady--
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"attachment.not.ready","message":"Key: errors.process.attachment.file.not.processed"}`)
		return
	}
	var body struct {
		Text        string `json:"text"`
		Attachments []struct {
			Type    string `json:"type"`
			Payload struct {
				Token   string                       `json:"token"`
				Photos  map[string]map[string]string `json:"photos"`
				Buttons json.RawMessage              `json:"buttons"`
			} `json:"payload"`
		} `json:"attachments"`
	}
	require.NoError(f.t, json.NewDecoder(r.Body).Decode(&body))
	m := sentMessage{ChatID: r.URL.Query().Get("chat_id"), Text: body.Text}
	for _, att := range body.Attachments {
		tok := att.Payload.Token + string(att.Payload.Buttons)
		for _, p := range att.Payload.Photos {
			tok = p["token"]
		}
		m.Attachments = append(m.Attachments, att.Type+":"+tok)
	}
	f.messages = append(f.messages, m)
	if len(f.messages) == f.fail {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"code":"chat.denied","message":"denied"}`)
		return
	}
	_, _ = fmt.Fprintf(w, `{"message":{"body":{"mid":"mid.%d"}}}`, len(f.messages))
}

func replyFile(kind messenger.Kind, name string) messenger.ReplyFile {
	content := "content-" + name
	return messenger.ReplyFile{
		Kind: kind,
		Name: name,
		Size: int64(len(content)),
		Open: func(context.Context) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil },
	}
}

func TestSendReplyTextOnly(t *testing.T) {
	api, a := newFakeAPI(t)

	id, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Text: "привет"})

	require.NoError(t, err)
	require.Equal(t, "mid.1", id)
	require.Equal(t, []sentMessage{{ChatID: "77", Text: "привет"}}, api.messages)
	require.Empty(t, api.uploads)
}

var buttons = []messenger.Button{{Text: "Да", Command: "/yes"}, {Text: "Сайт", URL: "https://example.com"}}

const wantKeyboard = `inline_keyboard:[[{"type":"callback","text":"Да","payload":"/yes"}],[{"type":"link","text":"Сайт","url":"https://example.com"}]]`

func TestSendReplyTextWithButtons(t *testing.T) {
	api, a := newFakeAPI(t)

	_, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Text: "привет", Buttons: buttons})

	require.NoError(t, err)
	require.Equal(t, []sentMessage{{ChatID: "77", Text: "привет", Attachments: []string{wantKeyboard}}}, api.messages)
}

func TestSendReplyFileWithButtons(t *testing.T) {
	api, a := newFakeAPI(t)
	reply := messenger.Reply{Text: "файл", Files: []messenger.ReplyFile{replyFile(messenger.KindDocument, "c.pdf")}, Buttons: buttons}

	_, err := a.SendReply(t.Context(), token, "77", reply)

	require.NoError(t, err)
	require.Equal(t, []sentMessage{{ChatID: "77", Text: "файл", Attachments: []string{"file:file-1", wantKeyboard}}}, api.messages)
}

func TestSendReplyButtonsOnLastMessage(t *testing.T) {
	api, a := newFakeAPI(t)
	reply := messenger.Reply{Text: "файлы", Files: []messenger.ReplyFile{
		replyFile(messenger.KindPhoto, "a.jpg"),
		replyFile(messenger.KindDocument, "c.pdf"),
	}, Buttons: buttons}

	_, err := a.SendReply(t.Context(), token, "77", reply)

	require.NoError(t, err)
	require.Equal(t, []sentMessage{
		{ChatID: "77", Text: "файлы", Attachments: []string{"image:image-1"}},
		{ChatID: "77", Attachments: []string{"file:file-2", wantKeyboard}},
	}, api.messages)
}

func TestSendReplyButtonsTakeAttachmentPlace(t *testing.T) {
	api, a := newFakeAPI(t)
	var files []messenger.ReplyFile
	for i := range 12 {
		files = append(files, replyFile(messenger.KindPhoto, fmt.Sprintf("%d.jpg", i)))
	}

	_, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Files: files, Buttons: buttons})

	require.NoError(t, err)
	require.Len(t, api.messages, 2)
	require.Len(t, api.messages[0].Attachments, 11)
	require.Equal(t, []string{"image:image-12", wantKeyboard}, api.messages[1].Attachments)
}

func TestSendReplySplitsAndUploads(t *testing.T) {
	api, a := newFakeAPI(t)
	reply := messenger.Reply{Text: "файлы", Files: []messenger.ReplyFile{
		replyFile(messenger.KindPhoto, "a.jpg"),
		replyFile(messenger.KindVideo, "b.mp4"),
		replyFile(messenger.KindDocument, "c.pdf"),
		replyFile(messenger.KindAudio, "d.mp3"),
		replyFile(messenger.KindPhoto, "e.png"),
	}}

	id, err := a.SendReply(t.Context(), token, "77", reply)

	require.NoError(t, err)
	require.Equal(t, "mid.1", id)
	require.Equal(t, []string{
		"image:a.jpg:content-a.jpg",
		"video:b.mp4:content-b.mp4",
		"file:c.pdf:content-c.pdf",
		"audio:d.mp3:content-d.mp3",
		"image:e.png:content-e.png",
	}, api.uploads)
	require.Equal(t, []sentMessage{
		{ChatID: "77", Text: "файлы", Attachments: []string{"image:image-1", "video:video-2"}},
		{ChatID: "77", Attachments: []string{"file:file-3"}},
		{ChatID: "77", Attachments: []string{"audio:audio-4"}},
		{ChatID: "77", Attachments: []string{"image:image-5"}},
	}, api.messages)
}

func TestSendReplyTwelveAttachmentsPerMessage(t *testing.T) {
	api, a := newFakeAPI(t)
	var files []messenger.ReplyFile
	for i := range 13 {
		files = append(files, replyFile(messenger.KindPhoto, fmt.Sprintf("%d.jpg", i)))
	}

	_, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Files: files})

	require.NoError(t, err)
	require.Len(t, api.messages, 2)
	require.Len(t, api.messages[0].Attachments, 12)
	require.Len(t, api.messages[1].Attachments, 1)
}

func TestSendReplyRetriesAttachmentNotReady(t *testing.T) {
	api, a := newFakeAPI(t)
	api.notReady = 2

	id, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Files: []messenger.ReplyFile{replyFile(messenger.KindDocument, "c.pdf")}})

	require.NoError(t, err)
	require.Equal(t, "mid.1", id)
	require.Len(t, api.uploads, 1)
}

func TestSendReplyAttachmentNeverReady(t *testing.T) {
	api, a := newFakeAPI(t)
	api.notReady = notReadyAttempts

	_, err := a.SendReply(t.Context(), token, "77", messenger.Reply{Files: []messenger.ReplyFile{replyFile(messenger.KindDocument, "c.pdf")}})

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusBadRequest, pe.Status)
	require.Empty(t, api.messages)
}

func TestSendReplyStopsOnError(t *testing.T) {
	api, a := newFakeAPI(t)
	api.fail = 1
	reply := messenger.Reply{Text: "файлы", Files: []messenger.ReplyFile{
		replyFile(messenger.KindDocument, "c.pdf"),
		replyFile(messenger.KindDocument, "d.pdf"),
	}}

	_, err := a.SendReply(t.Context(), token, "77", reply)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusForbidden, pe.Status)
	require.Len(t, api.messages, 1)
	require.Len(t, api.uploads, 1)
}
