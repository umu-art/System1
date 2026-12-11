package messenger

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Adapter скрывает различия платформ мессенджеров, на каждую платформу своя реализация.
type Adapter interface {
	// Вызывает webhook handler.

	// SecretFromHeader достаёт секрет канала из заголовка, в котором его передаёт платформа.
	SecretFromHeader(h http.Header) string
	// Inspect разбирает часть обновления и решает, сохранять ли его в inbox, ошибка значит, что тело не разобрать.
	Inspect(body []byte) (Inspection, error)

	// Вызывает worker inbox.

	// Parse переводит сохранённое обновление в единое сообщение.
	Parse(payload []byte) (Message, error)
	// DownloadURL каждый раз получает новую ссылку на скачивание файла по File.Ref.
	DownloadURL(ctx context.Context, token, ref string) (string, error)

	// Вызывает отправка ответов.

	// SendReply отправляет ответ в чат и возвращает ID первого отправленного сообщения на платформе.
	SendReply(ctx context.Context, token, chatID string, r Reply) (string, error)

	// Вызывает управление каналами.

	// GetBot проверяет токен и возвращает бота, которому он принадлежит.
	GetBot(ctx context.Context, token string) (Bot, error)
	// SetWebhook подписывает бота на нужные шлюзу обновления, платформа присылает их на url с секретом.
	SetWebhook(ctx context.Context, token, url, secret string) error
	DeleteWebhook(ctx context.Context, token, url string) error
}

// Inspection — решение webhook handler, сохранять ли обновление, и ключи строки inbox.
type Inspection struct {
	Store          bool
	ExternalChatID string
	DedupKey       string
}

// Message — входящее сообщение в формате, общем для всех платформ.
type Message struct {
	ExternalChatID    string
	ExternalUserID    string
	DisplayName       string
	Language          string
	ExternalMessageID string
	SentAt            time.Time
	Text              string
	Files             []File
	// DroppedFiles — сколько файлов сообщения платформа не даёт скачать, потому что они слишком большие.
	DroppedFiles int
}

// Kind — вид файла.
type Kind string

const (
	KindPhoto    Kind = "photo"
	KindVideo    Kind = "video"
	KindAudio    Kind = "audio"
	KindDocument Kind = "document"
)

// File — файл входящего сообщения, Ref передаётся в DownloadURL.
type File struct {
	Kind Kind
	Ref  string
	Name string
}

// Reply — ответ клиенту: текст и файлы.
type Reply struct {
	Text  string
	Files []ReplyFile
}

// ReplyFile — файл ответа, Open начинает читать содержимое из файлового сервиса, закрывает его вызывающий.
type ReplyFile struct {
	Kind Kind
	Name string
	Size int64
	Open func(ctx context.Context) (io.ReadCloser, error)
}

// Bot — бот на платформе.
type Bot struct {
	ExternalID string
	Username   string
}

// Error — платформа ответила ошибкой, Status — HTTP-код ответа.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: status %d", e.Message, e.Status)
}
