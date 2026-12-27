package max

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

const (
	updateMessageCreated  = "message_created"
	updateBotStarted      = "bot_started"
	updateBotStopped      = "bot_stopped"
	updateMessageCallback = "message_callback"
)

var updateTypes = []string{updateMessageCreated, updateBotStarted, updateBotStopped, updateMessageCallback}

const chatDialog = "dialog"

type update struct {
	UpdateType string    `json:"update_type"`
	Timestamp  int64     `json:"timestamp"`
	Message    *message  `json:"message"`
	ChatID     int64     `json:"chat_id"`
	User       *user     `json:"user"`
	Payload    string    `json:"payload"`
	UserLocale string    `json:"user_locale"`
	Callback   *callback `json:"callback"`
}

type callback struct {
	Timestamp  int64  `json:"timestamp"`
	CallbackID string `json:"callback_id"`
	Payload    string `json:"payload"`
	User       *user  `json:"user"`
}

type message struct {
	Sender    *user     `json:"sender"`
	Recipient recipient `json:"recipient"`
	Timestamp int64     `json:"timestamp"`
	Body      *body     `json:"body"`
}

type user struct {
	UserID    int64  `json:"user_id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	IsBot     bool   `json:"is_bot"`
}

type recipient struct {
	ChatID   int64  `json:"chat_id"`
	ChatType string `json:"chat_type"`
}

type body struct {
	Mid         string       `json:"mid"`
	Text        string       `json:"text"`
	Attachments []attachment `json:"attachments"`
}

type attachment struct {
	Type    string `json:"type"`
	Payload struct {
		URL      string `json:"url"`
		Filename string `json:"filename"`
	} `json:"payload"`
}

func (a *Adapter) Inspect(raw []byte) (messenger.Inspection, error) {
	u, err := parseUpdate(raw)
	if err != nil {
		return messenger.Inspection{}, err
	}
	switch u.UpdateType {
	case updateBotStarted:
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: formatID(u.ChatID),
			DedupKey:       fmt.Sprintf("bot_started:%d:%d", u.ChatID, u.Timestamp),
		}, nil
	case updateBotStopped:
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: formatID(u.ChatID),
			DedupKey:       fmt.Sprintf("bot_stopped:%d:%d", u.ChatID, u.Timestamp),
		}, nil
	case updateMessageCreated:
		m := u.Message
		if !fromPerson(m) || (text(m.Body) == "" && len(files(m.Body)) == 0) {
			return messenger.Inspection{}, nil
		}
		if m.Body.Mid == "" {
			return messenger.Inspection{}, errors.New("max: parse update: message without mid")
		}
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: formatID(m.Recipient.ChatID),
			DedupKey:       m.Body.Mid,
		}, nil
	case updateMessageCallback:
		if !pressedByPerson(u) {
			return messenger.Inspection{}, nil
		}
		return messenger.Inspection{
			Store:          true,
			ExternalChatID: formatID(u.Message.Recipient.ChatID),
			DedupKey:       "callback:" + u.Callback.CallbackID,
		}, nil
	default:
		return messenger.Inspection{}, nil
	}
}

func (a *Adapter) Parse(payload []byte) (messenger.Event, error) {
	u, err := parseUpdate(payload)
	if err != nil {
		return messenger.Event{}, err
	}
	switch u.UpdateType {
	case updateBotStarted:
		start := "/start"
		if u.Payload != "" {
			start += " " + u.Payload
		}
		return messenger.Event{
			Kind:           messenger.EventMessage,
			ExternalChatID: formatID(u.ChatID),
			ExternalUserID: formatID(u.User.UserID),
			Message: messenger.Message{
				DisplayName: displayName(u.User),
				Language:    u.UserLocale,
				SentAt:      time.UnixMilli(u.Timestamp).UTC(),
				Text:        start,
			},
		}, nil
	case updateBotStopped:
		return messenger.Event{
			Kind:           messenger.EventClientBlocked,
			ExternalChatID: formatID(u.ChatID),
			ExternalUserID: formatID(u.User.UserID),
		}, nil
	case updateMessageCreated:
		m := u.Message
		if !fromPerson(m) {
			return messenger.Event{}, errors.New("max: update is not a message from a person")
		}
		return messenger.Event{
			Kind:           messenger.EventMessage,
			ExternalChatID: formatID(m.Recipient.ChatID),
			ExternalUserID: formatID(m.Sender.UserID),
			Message: messenger.Message{
				DisplayName:       displayName(m.Sender),
				Language:          u.UserLocale,
				ExternalMessageID: m.Body.Mid,
				SentAt:            time.UnixMilli(m.Timestamp).UTC(),
				Text:              text(m.Body),
				Files:             files(m.Body),
			},
		}, nil
	case updateMessageCallback:
		if !pressedByPerson(u) {
			return messenger.Event{}, errors.New("max: callback is not pressed by a person")
		}
		c := u.Callback
		return messenger.Event{
			Kind:           messenger.EventMessage,
			ExternalChatID: formatID(u.Message.Recipient.ChatID),
			ExternalUserID: formatID(c.User.UserID),
			Message: messenger.Message{
				DisplayName:       displayName(c.User),
				Language:          u.UserLocale,
				ExternalMessageID: c.CallbackID,
				SentAt:            time.UnixMilli(c.Timestamp).UTC(),
				Text:              c.Payload,
				CallbackID:        c.CallbackID,
			},
		}, nil
	default:
		return messenger.Event{}, fmt.Errorf("max: unsupported update type %q", u.UpdateType)
	}
}

func parseUpdate(raw []byte) (update, error) {
	var u update
	if err := json.Unmarshal(raw, &u); err != nil {
		return update{}, fmt.Errorf("max: parse update: %w", err)
	}
	switch {
	case u.UpdateType == "":
		return update{}, errors.New("max: parse update: no update_type")
	case u.UpdateType == updateBotStarted && u.User == nil:
		return update{}, errors.New("max: parse update: bot_started without user")
	case u.UpdateType == updateBotStopped && u.User == nil:
		return update{}, errors.New("max: parse update: bot_stopped without user")
	case u.UpdateType == updateMessageCreated && u.Message == nil:
		return update{}, errors.New("max: parse update: message_created without message")
	case u.UpdateType == updateMessageCallback && u.Callback == nil:
		return update{}, errors.New("max: parse update: message_callback without callback")
	}
	return u, nil
}

func fromPerson(m *message) bool {
	return m.Recipient.ChatType == chatDialog && m.Sender != nil && !m.Sender.IsBot && m.Body != nil
}

func pressedByPerson(u update) bool {
	c := u.Callback
	return u.Message != nil && u.Message.Recipient.ChatType == chatDialog && c.CallbackID != "" && c.User != nil && !c.User.IsBot && strings.TrimSpace(c.Payload) != ""
}

func displayName(u *user) string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

func text(b *body) string {
	if strings.TrimSpace(b.Text) == "" {
		return ""
	}
	return b.Text
}

func files(b *body) []messenger.File {
	var out []messenger.File
	for i, att := range b.Attachments {
		kind, ok := fileKind(att.Type)
		if !ok {
			continue
		}
		out = append(out, messenger.File{Kind: kind, Ref: formatRef(b.Mid, i), Name: att.Payload.Filename})
	}
	return out
}

func fileKind(attachmentType string) (messenger.Kind, bool) {
	switch attachmentType {
	case "image":
		return messenger.KindPhoto, true
	case "video":
		return messenger.KindVideo, true
	case "audio":
		return messenger.KindAudio, true
	case "file":
		return messenger.KindDocument, true
	default:
		return "", false
	}
}

func formatRef(mid string, index int) string {
	return mid + ":" + strconv.Itoa(index)
}

func parseRef(ref string) (string, int, error) {
	mid, index, ok := strings.Cut(ref, ":")
	i, err := strconv.Atoi(index)
	if !ok || mid == "" || err != nil || i < 0 {
		return "", 0, fmt.Errorf("max: invalid file ref %q", ref)
	}
	return mid, i, nil
}

func formatID(id int64) string {
	return strconv.FormatInt(id, 10)
}
