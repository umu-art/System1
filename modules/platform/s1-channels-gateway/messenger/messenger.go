package messenger

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Adapter interface {
	SecretFromHeader(h http.Header) string
	Inspect(body []byte) (Inspection, error)

	Parse(payload []byte) (Event, error)
	DownloadURL(ctx context.Context, token, ref string) (string, error)

	SendReply(ctx context.Context, token, chatID string, r Reply) (string, error)
	AnswerCallback(ctx context.Context, token, callbackID string) error

	GetBot(ctx context.Context, token string) (Bot, error)
	SetWebhook(ctx context.Context, token, url, secret string) error
	DeleteWebhook(ctx context.Context, token, url string) error
	FetchUpdates(ctx context.Context, token, cursor string, wait time.Duration) (Updates, error)
}

type Inspection struct {
	Store          bool
	ExternalChatID string
	DedupKey       string
}

type EventKind string

const (
	EventMessage         EventKind = "message"
	EventClientBlocked   EventKind = "client_blocked"
	EventClientUnblocked EventKind = "client_unblocked"
)

type Event struct {
	Kind           EventKind
	ExternalChatID string
	ExternalUserID string
	Message        Message
}

type Message struct {
	DisplayName       string
	Language          string
	ExternalMessageID string
	SentAt            time.Time
	Text              string
	Files             []File
	DroppedFiles      int
	CallbackID        string
}

type Kind string

const (
	KindPhoto    Kind = "photo"
	KindVideo    Kind = "video"
	KindAudio    Kind = "audio"
	KindDocument Kind = "document"
)

type File struct {
	Kind Kind
	Ref  string
	Name string
}

type Reply struct {
	Text    string
	Files   []ReplyFile
	Buttons []Button
}

type Button struct {
	Text    string
	Command string
	URL     string
}

type ReplyFile struct {
	Kind Kind
	Name string
	Size int64
	Open func(ctx context.Context) (io.ReadCloser, error)
}

type Bot struct {
	ExternalID string
	Username   string
}

var (
	ErrMaybeSent        = errors.New("request may have reached the platform")
	ErrClientBlockedBot = errors.New("client blocked the bot")
)

type Error struct {
	Status     int
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: status %d", e.Message, e.Status)
}
