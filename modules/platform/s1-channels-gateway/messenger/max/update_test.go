package max

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

const person = `{"user_id":5,"first_name":"Анна","last_name":"Петрова","is_bot":false}`

const botStopped = `{"update_type":"bot_stopped","timestamp":1737500130100,"chat_id":77,"user":` + person + `}`

func messageCreated(sender, chatType, body string) string {
	return fmt.Sprintf(`{"update_type":"message_created","timestamp":1737500130200,"user_locale":"ru","message":{
		"sender":%s,
		"recipient":{"chat_id":77,"chat_type":%q,"user_id":5},
		"timestamp":1737500130100,
		"body":%s
	}}`, sender, chatType, body)
}

func messageCallback(user, chatType, payload string) string {
	return fmt.Sprintf(`{"update_type":"message_callback","timestamp":1737500130300,"user_locale":"ru",
		"callback":{"timestamp":1737500130200,"callback_id":"cb-1","payload":%q,"user":%s},
		"message":{"sender":{"user_id":9,"is_bot":true},"recipient":{"chat_id":77,"chat_type":%q},"timestamp":1737500130100,"body":{"mid":"mid.1"}}}`,
		payload, user, chatType)
}

func TestInspect(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	stored := func(chatID, key string) messenger.Inspection {
		return messenger.Inspection{Store: true, ExternalChatID: chatID, DedupKey: key}
	}

	tests := []struct {
		name string
		body string
		want messenger.Inspection
	}{
		{"text in dialog", messageCreated(person, "dialog", `{"mid":"mid.1","text":"привет"}`), stored("77", "mid.1")},
		{"image only", messageCreated(person, "dialog", `{"mid":"mid.1","attachments":[{"type":"image","payload":{"url":"u"}}]}`), stored("77", "mid.1")},
		{"group chat", messageCreated(person, "chat", `{"mid":"mid.1","text":"привет"}`), messenger.Inspection{}},
		{"channel post without sender", messageCreated(`null`, "dialog", `{"mid":"mid.1","text":"привет"}`), messenger.Inspection{}},
		{"from bot", messageCreated(`{"user_id":9,"is_bot":true}`, "dialog", `{"mid":"mid.1","text":"привет"}`), messenger.Inspection{}},
		{"no body", messageCreated(person, "dialog", `null`), messenger.Inspection{}},
		{"blank text", messageCreated(person, "dialog", `{"mid":"mid.1","text":"  "}`), messenger.Inspection{}},
		{"sticker only", messageCreated(person, "dialog", `{"mid":"mid.1","attachments":[{"type":"sticker","payload":{"url":"u"}}]}`), messenger.Inspection{}},
		{"bot started", `{"update_type":"bot_started","timestamp":1737500130100,"chat_id":77,"user":` + person + `}`, stored("77", "bot_started:77:1737500130100")},
		{"bot stopped", botStopped, stored("77", "bot_stopped:77:1737500130100")},
		{"button pressed", messageCallback(person, "dialog", "/yes"), stored("77", "callback:cb-1")},
		{"button pressed in group", messageCallback(person, "chat", "/yes"), messenger.Inspection{}},
		{"button pressed by bot", messageCallback(`{"user_id":9,"is_bot":true}`, "dialog", "/yes"), messenger.Inspection{}},
		{"button without payload", messageCallback(person, "dialog", ""), messenger.Inspection{}},
		{"button on deleted message", `{"update_type":"message_callback","timestamp":1,"callback":{"callback_id":"cb-1","payload":"/yes","user":` + person + `},"message":null}`, messenger.Inspection{}},
		{"other update", `{"update_type":"message_edited","timestamp":1,"message":{}}`, messenger.Inspection{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := a.Inspect([]byte(tt.body))

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestInspectInvalid(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())

	for _, body := range []string{
		`not json`,
		`{"timestamp":1}`,
		`{"update_type":"message_created","timestamp":1}`,
		`{"update_type":"bot_started","timestamp":1,"chat_id":77}`,
		`{"update_type":"bot_stopped","timestamp":1,"chat_id":77}`,
		`{"update_type":"message_callback","timestamp":1,"message":{}}`,
	} {
		_, err := a.Inspect([]byte(body))
		require.Error(t, err, body)
	}
}

func TestParseMessage(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	body := messageCreated(person, "dialog", `{"mid":"mid.1","text":"смотрите","attachments":[
		{"type":"image","payload":{"photo_id":1,"token":"t","url":"https://cdn/i"}},
		{"type":"sticker","payload":{"url":"https://cdn/s"}},
		{"type":"file","payload":{"url":"https://cdn/f","filename":"a.pdf","size":10}},
		{"type":"video","payload":{"url":"https://cdn/v","token":"t"}},
		{"type":"audio","payload":{"url":"https://cdn/a","token":"t"}}
	]}`)

	got, err := a.Parse([]byte(body))

	require.NoError(t, err)
	require.Equal(t, messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: "77",
		ExternalUserID: "5",
		Message: messenger.Message{
			DisplayName:       "Анна Петрова",
			Language:          "ru",
			ExternalMessageID: "mid.1",
			SentAt:            time.UnixMilli(1737500130100).UTC(),
			Text:              "смотрите",
			Files: []messenger.File{
				{Kind: messenger.KindPhoto, Ref: "mid.1:0"},
				{Kind: messenger.KindDocument, Ref: "mid.1:2", Name: "a.pdf"},
				{Kind: messenger.KindVideo, Ref: "mid.1:3"},
				{Kind: messenger.KindAudio, Ref: "mid.1:4"},
			},
		},
	}, got)
}

func TestParseBotStarted(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	base := messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: "77",
		ExternalUserID: "5",
		Message: messenger.Message{
			DisplayName: "Анна Петрова",
			Language:    "ru-RU",
			SentAt:      time.UnixMilli(1737500130100).UTC(),
		},
	}

	tests := []struct {
		name    string
		payload string
		text    string
	}{
		{"without payload", ``, "/start"},
		{"with payload", `,"payload":"promo-42"`, "/start promo-42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"update_type":"bot_started","timestamp":1737500130100,"chat_id":77,"user_locale":"ru-RU","user":` + person + tt.payload + `}`

			got, err := a.Parse([]byte(body))

			want := base
			want.Message.Text = tt.text
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
}

func TestParseBotStopped(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())

	got, err := a.Parse([]byte(botStopped))

	require.NoError(t, err)
	require.Equal(t, messenger.Event{Kind: messenger.EventClientBlocked, ExternalChatID: "77", ExternalUserID: "5"}, got)
}

func TestParseCallback(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())

	got, err := a.Parse([]byte(messageCallback(person, "dialog", "/yes")))

	require.NoError(t, err)
	require.Equal(t, messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: "77",
		ExternalUserID: "5",
		Message: messenger.Message{
			DisplayName:       "Анна Петрова",
			Language:          "ru",
			ExternalMessageID: "cb-1",
			SentAt:            time.UnixMilli(1737500130200).UTC(),
			Text:              "/yes",
			CallbackID:        "cb-1",
		},
	}, got)
}

func TestParseNotFromPerson(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())

	_, err := a.Parse([]byte(messageCreated(person, "chat", `{"mid":"mid.1","text":"привет"}`)))

	require.Error(t, err)
}
