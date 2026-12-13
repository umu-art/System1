package telegram

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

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
	require.Equal(t, messenger.Message{
		ExternalChatID:    "42",
		ExternalUserID:    "43",
		DisplayName:       "Ann Lee",
		Language:          "ru",
		ExternalMessageID: "5",
		SentAt:            time.Unix(1700000000, 0).UTC(),
		Text:              "look",
		Files:             []messenger.File{{Kind: messenger.KindPhoto, Ref: "big"}},
	}, got)
}

func TestParseTooLargeFile(t *testing.T) {
	a := New(APIURL, testutil.DiscardLog())
	body := `{"update_id":7,"message":{"chat":{"id":42,"type":"private"},"from":{"id":42,"first_name":"Ann"},
		"document":{"file_id":"f","file_name":"a.pdf","file_size":20971521}}}`

	got, err := a.Parse([]byte(body))

	require.NoError(t, err)
	require.Empty(t, got.Files)
	require.Equal(t, 1, got.DroppedFiles)
}
