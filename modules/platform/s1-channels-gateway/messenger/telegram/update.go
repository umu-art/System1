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

const maxDownloadSize = 20 << 20

const chatPrivate = "private"

const (
	memberStatusKicked = "kicked"
	memberStatusMember = "member"
)

type update struct {
	UpdateID      *int64             `json:"update_id"`
	Message       *message           `json:"message"`
	CallbackQuery *callbackQuery     `json:"callback_query"`
	MyChatMember  *chatMemberUpdated `json:"my_chat_member"`
}

type chatMemberUpdated struct {
	Chat          chat  `json:"chat"`
	From          *user `json:"from"`
	NewChatMember struct {
		Status string `json:"status"`
	} `json:"new_chat_member"`
}

type callbackQuery struct {
	ID      string   `json:"id"`
	From    *user    `json:"from"`
	Message *message `json:"message"`
	Data    string   `json:"data"`
}

type message struct {
	MessageID int64  `json:"message_id"`
	From      *user  `json:"from"`
	Chat      chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text"`
	Caption   string `json:"caption"`
	Photo     []file `json:"photo"`
	Video     *file  `json:"video"`
	Audio     *file  `json:"audio"`
	Voice     *file  `json:"voice"`
	Document  *file  `json:"document"`
	VideoNote *file  `json:"video_note"`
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

func (a *Adapter) Inspect(body []byte) (messenger.Inspection, error) {
	u, err := parseUpdate(body)
	if err != nil {
		return messenger.Inspection{}, err
	}
	if q := u.CallbackQuery; q != nil {
		if !pressedByPerson(q) {
			return messenger.Inspection{}, nil
		}
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: strconv.FormatInt(q.Message.Chat.ID, 10),
			DedupKey:       strconv.FormatInt(*u.UpdateID, 10),
		}, nil
	}
	if c := u.MyChatMember; c != nil {
		if _, ok := blockEventKind(c); !ok {
			return messenger.Inspection{}, nil
		}
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: strconv.FormatInt(c.Chat.ID, 10),
			DedupKey:       strconv.FormatInt(*u.UpdateID, 10),
		}, nil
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

func (a *Adapter) Parse(payload []byte) (messenger.Event, error) {
	u, err := parseUpdate(payload)
	if err != nil {
		return messenger.Event{}, err
	}
	if u.CallbackQuery != nil {
		return parseCallback(u.CallbackQuery)
	}
	if u.MyChatMember != nil {
		return parseMyChatMember(u.MyChatMember)
	}
	m := u.Message
	if !fromPerson(m) {
		return messenger.Event{}, errors.New("telegram: update is not a message from a person")
	}
	msg := messenger.Message{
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
	return messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: strconv.FormatInt(m.Chat.ID, 10),
		ExternalUserID: strconv.FormatInt(m.From.ID, 10),
		Message:        msg,
	}, nil
}

func parseMyChatMember(c *chatMemberUpdated) (messenger.Event, error) {
	kind, ok := blockEventKind(c)
	if !ok {
		return messenger.Event{}, errors.New("telegram: my_chat_member does not say that a client blocked or unblocked the bot")
	}
	return messenger.Event{
		Kind:           kind,
		ExternalChatID: strconv.FormatInt(c.Chat.ID, 10),
		ExternalUserID: strconv.FormatInt(c.From.ID, 10),
	}, nil
}

func blockEventKind(c *chatMemberUpdated) (messenger.EventKind, bool) {
	if c.Chat.Type != chatPrivate || c.From == nil {
		return "", false
	}
	switch c.NewChatMember.Status {
	case memberStatusKicked:
		return messenger.EventClientBlocked, true
	case memberStatusMember:
		return messenger.EventClientUnblocked, true
	default:
		return "", false
	}
}

func parseCallback(q *callbackQuery) (messenger.Event, error) {
	if !pressedByPerson(q) {
		return messenger.Event{}, errors.New("telegram: callback is not pressed by a person")
	}
	return messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: strconv.FormatInt(q.Message.Chat.ID, 10),
		ExternalUserID: strconv.FormatInt(q.From.ID, 10),
		Message: messenger.Message{
			DisplayName:       strings.TrimSpace(q.From.FirstName + " " + q.From.LastName),
			Language:          q.From.LanguageCode,
			ExternalMessageID: q.ID,
			Text:              q.Data,
			CallbackID:        q.ID,
		},
	}, nil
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

func pressedByPerson(q *callbackQuery) bool {
	return q.ID != "" && q.Message != nil && q.Message.Chat.Type == chatPrivate && q.From != nil && !q.From.IsBot && strings.TrimSpace(q.Data) != ""
}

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

func fileOf(m *message) (messenger.Kind, *file) {
	switch {
	case len(m.Photo) > 0:
		return messenger.KindPhoto, &m.Photo[len(m.Photo)-1]
	case m.Video != nil:
		return messenger.KindVideo, m.Video
	case m.VideoNote != nil:
		return messenger.KindVideo, m.VideoNote
	case m.Audio != nil:
		return messenger.KindAudio, m.Audio
	case m.Voice != nil:
		return messenger.KindAudio, m.Voice
	case m.Document != nil:
		return messenger.KindDocument, m.Document
	default:
		return "", nil
	}
}
