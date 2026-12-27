package telegram

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

func myChatMember(chatType, status string) string {
	return fmt.Sprintf(`{"update_id":7,"my_chat_member":{"chat":{"id":42,"type":%q},"from":{"id":43},"date":1700000000,
		"old_chat_member":{"status":"left"},"new_chat_member":{"user":{"id":1,"is_bot":true},"status":%q}}}`, chatType, status)
}

func TestInspect(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	tests := []struct {
		name string
		body string
		want messenger.Inspection
	}{
		{
			name: "text from person",
			body: `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42},"text":"hi"}}`,
			want: messenger.Inspection{Store: true, ExternalChatID: "42", DedupKey: "7"},
		},
		{
			name: "file without text",
			body: `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42},"document":{"file_id":"f"}}}`,
			want: messenger.Inspection{Store: true, ExternalChatID: "42", DedupKey: "7"},
		},
		{
			name: "group chat",
			body: `{"update_id":7,"message":{"chat":{"id":-1,"type":"group"},"from":{"id":42},"text":"hi"}}`,
		},
		{
			name: "bot sender",
			body: `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42,"is_bot":true},"text":"hi"}}`,
		},
		{
			name: "no text and no file",
			body: `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42},"text":"  ","sticker":{}}}`,
		},
		{
			name: "button pressed",
			body: `{"update_id":7,"callback_query":{"id":"cb-1","from":{"id":43},"message":{"chat":{"id":42,"type":"private"},"from":{"id":1,"is_bot":true}},"data":"/yes"}}`,
			want: messenger.Inspection{Store: true, ExternalChatID: "42", DedupKey: "7"},
		},
		{
			name: "button pressed in group",
			body: `{"update_id":7,"callback_query":{"id":"cb-1","from":{"id":43},"message":{"chat":{"id":-1,"type":"group"}},"data":"/yes"}}`,
		},
		{
			name: "button without message",
			body: `{"update_id":7,"callback_query":{"id":"cb-1","from":{"id":43},"inline_message_id":"i","data":"/yes"}}`,
		},
		{
			name: "button without data",
			body: `{"update_id":7,"callback_query":{"id":"cb-1","from":{"id":43},"message":{"chat":{"id":42,"type":"private"}},"game_short_name":"g"}}`,
		},
		{
			name: "bot blocked",
			body: myChatMember("private", "kicked"),
			want: messenger.Inspection{Store: true, ExternalChatID: "42", DedupKey: "7"},
		},
		{
			name: "bot unblocked",
			body: myChatMember("private", "member"),
			want: messenger.Inspection{Store: true, ExternalChatID: "42", DedupKey: "7"},
		},
		{
			name: "bot removed from group",
			body: myChatMember("group", "kicked"),
		},
		{
			name: "bot status without meaning for client",
			body: myChatMember("private", "restricted"),
		},
		{
			name: "bot status without fields",
			body: `{"update_id":7,"my_chat_member":{}}`,
		},
		{
			name: "not a message",
			body: `{"update_id":7,"edited_message":{"chat":{"id":42,"type":"private"},"from":{"id":42},"text":"hi"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := a.Inspect([]byte(tt.body))

			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestInspectInvalidBody(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	for _, body := range []string{`not json`, `{"message":{}}`, `{"update_id":"7"}`} {
		_, err := a.Inspect([]byte(body))

		require.Error(t, err, body)
	}
}

func TestParse(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	body := `{"update_id":7,"message":{"message_id":5,"date":1700000000,
		"chat":{"id":42,"type":"private"},
		"from":{"id":43,"first_name":"Ann","last_name":"Lee","language_code":"ru"},
		"caption":"look","photo":[{"file_id":"small","file_size":10},{"file_id":"big","file_size":100}]}}`

	got, err := a.Parse([]byte(body))

	require.NoError(t, err)
	require.Equal(t, messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: "42",
		ExternalUserID: "43",
		Message: messenger.Message{
			DisplayName:       "Ann Lee",
			Language:          "ru",
			ExternalMessageID: "5",
			SentAt:            time.Unix(1700000000, 0).UTC(),
			Text:              "look",
			Files:             []messenger.File{{Kind: messenger.KindPhoto, Ref: "big"}},
		},
	}, got)
}

func TestParseCallback(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	body := `{"update_id":7,"callback_query":{"id":"cb-1",
		"from":{"id":43,"first_name":"Ann","last_name":"Lee","language_code":"ru"},
		"message":{"message_id":5,"date":1700000000,"chat":{"id":42,"type":"private"},"from":{"id":1,"is_bot":true}},
		"data":"/yes"}}`

	got, err := a.Parse([]byte(body))

	require.NoError(t, err)
	require.Equal(t, messenger.Event{
		Kind:           messenger.EventMessage,
		ExternalChatID: "42",
		ExternalUserID: "43",
		Message: messenger.Message{
			DisplayName:       "Ann Lee",
			Language:          "ru",
			ExternalMessageID: "cb-1",
			Text:              "/yes",
			CallbackID:        "cb-1",
		},
	}, got)
}

func TestParseMyChatMember(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	for status, kind := range map[string]messenger.EventKind{
		"kicked": messenger.EventClientBlocked,
		"member": messenger.EventClientUnblocked,
	} {
		got, err := a.Parse([]byte(myChatMember("private", status)))

		require.NoError(t, err)
		require.Equal(t, messenger.Event{Kind: kind, ExternalChatID: "42", ExternalUserID: "43"}, got)
	}

	_, err := a.Parse([]byte(myChatMember("group", "kicked")))
	require.Error(t, err)
}

func TestParseTooLargeFile(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	body := `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42,"first_name":"Ann"},
		"document":{"file_id":"f","file_name":"a.pdf","file_size":20971521}}}`

	got, err := a.Parse([]byte(body))

	require.NoError(t, err)
	require.Empty(t, got.Message.Files)
	require.Equal(t, 1, got.Message.DroppedFiles)
}
