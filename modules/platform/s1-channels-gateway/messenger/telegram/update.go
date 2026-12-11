package telegram

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

// maxDownloadSize — самый большой файл, который бот может скачать через getFile.
const maxDownloadSize = 20 << 20

const chatPrivate = "private"

type update struct {
	UpdateID *int64   `json:"update_id"`
	Message  *message `json:"message"`
}

type message struct {
	MessageID int64  `json:"message_id"`
	From      *user  `json:"from"`
	Chat      chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
	// Caption — подпись к файлу сообщения.
	Caption string `json:"caption"`
	// Photo — одна фотография в нескольких размерах, от меньшего к большему.
	Photo    []file `json:"photo"`
	Video    *file  `json:"video"`
	Audio    *file  `json:"audio"`
	Document *file  `json:"document"`
}

type user struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	LanguageCode string `json:"language_code"`
}

type chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type file struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	FileName string `json:"file_name"`
}

// Inspect сохраняет только сообщения людей в личных чатах, в которых есть текст или файл, ключ дедупликации — update_id.
func (a *Adapter) Inspect(body []byte) (messenger.Inspection, error) {
	u, err := parseUpdate(body)
	if err != nil {
		return messenger.Inspection{}, err
	}
	m := u.Message
	if !fromPerson(m) {
		return messenger.Inspection{}, nil
	}
	if _, f := fileOf(m); text(m) == "" && f == nil {
		return messenger.Inspection{}, nil
	}
	return messenger.Inspection{
		Store:          true,
		ExternalChatID: strconv.FormatInt(m.Chat.ID, 10),
		DedupKey:       strconv.FormatInt(*u.UpdateID, 10),
	}, nil
}

// Parse переводит сообщение в единое, файл больше maxDownloadSize попадает только в DroppedFiles.
func (a *Adapter) Parse(payload []byte) (messenger.Message, error) {
	u, err := parseUpdate(payload)
	if err != nil {
		return messenger.Message{}, err
	}
	m := u.Message
	if !fromPerson(m) {
		return messenger.Message{}, errors.New("telegram: update is not a message from a person")
	}
	msg := messenger.Message{
		ExternalChatID:    strconv.FormatInt(m.Chat.ID, 10),
		ExternalUserID:    strconv.FormatInt(m.From.ID, 10),
		DisplayName:       strings.TrimSpace(m.From.FirstName + " " + m.From.LastName),
		Language:          m.From.LanguageCode,
		ExternalMessageID: strconv.FormatInt(m.MessageID, 10),
		SentAt:            time.Unix(m.Date, 0).UTC(),
		Text:              text(m),
	}
	kind, f := fileOf(m)
	switch {
	case f == nil:
	case f.FileSize > maxDownloadSize:
		msg.DroppedFiles = 1
	default:
		msg.Files = []messenger.File{{Kind: kind, Ref: f.FileID, Name: f.FileName}}
	}
	return msg, nil
}

func parseUpdate(body []byte) (update, error) {
	var u update
	if err := json.Unmarshal(body, &u); err != nil {
		return update{}, fmt.Errorf("telegram: parse update: %w", err)
	}
	if u.UpdateID == nil {
		return update{}, errors.New("telegram: parse update: no update_id")
	}
	return u, nil
}

func fromPerson(m *message) bool {
	return m != nil && m.Chat.Type == chatPrivate && m.From != nil && !m.From.IsBot
}

// text возвращает текст сообщения или подпись к его файлу, пробельный текст считается пустым.
func text(m *message) string {
	t := m.Text
	if t == "" {
		t = m.Caption
	}
	if strings.TrimSpace(t) == "" {
		return ""
	}
	return t
}

// fileOf возвращает файл сообщения, у фотографии берётся самый большой размер.
func fileOf(m *message) (messenger.Kind, *file) {
	switch {
	case len(m.Photo) > 0:
		return messenger.KindPhoto, &m.Photo[len(m.Photo)-1]
	case m.Video != nil:
		return messenger.KindVideo, m.Video
	case m.Audio != nil:
		return messenger.KindAudio, m.Audio
	case m.Document != nil:
		return messenger.KindDocument, m.Document
	default:
		return "", nil
	}
}
