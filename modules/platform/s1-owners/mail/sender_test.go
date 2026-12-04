package mail

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoginMessage(t *testing.T) {
	s := NewSender("smtp.example.com", "465", "info@system1.pro", "secret", "info@system1.pro")
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

	raw, err := s.loginMessage("ivan@example.com", "042917", 10*time.Minute, now)
	require.NoError(t, err)

	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	require.NoError(t, err)
	from, err := msg.Header.AddressList("From")
	require.NoError(t, err)
	require.Equal(t, []*netmail.Address{{Name: "System1", Address: "info@system1.pro"}}, from)
	to, err := msg.Header.AddressList("To")
	require.NoError(t, err)
	require.Equal(t, "ivan@example.com", to[0].Address)
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	require.NoError(t, err)
	require.Equal(t, "Код входа в System1", subject)
	require.Regexp(t, `^<[0-9a-f]{32}@system1\.pro>$`, msg.Header.Get("Message-ID"))
	date, err := msg.Header.Date()
	require.NoError(t, err)
	require.True(t, now.Equal(date))

	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	require.NoError(t, err)
	require.Equal(t, "multipart/alternative", mediaType)
	parts := multipart.NewReader(msg.Body, params["boundary"])
	bodies := map[string]string{}
	for {
		p, err := parts.NextRawPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		require.Equal(t, "quoted-printable", p.Header.Get("Content-Transfer-Encoding"))
		b, err := io.ReadAll(quotedprintable.NewReader(p))
		require.NoError(t, err)
		bodies[p.Header.Get("Content-Type")] = string(b)
	}
	require.Len(t, bodies, 2)
	text := bodies["text/plain; charset=utf-8"]
	html := bodies["text/html; charset=utf-8"]
	require.Contains(t, text, "Ваш код входа: 042917")
	require.Contains(t, text, "Код действует 10 минут")
	require.Contains(t, html, "042917")
	require.Contains(t, html, "Код действует 10 минут")
	require.NotContains(t, html, "{{")
}

func TestMinutes(t *testing.T) {
	tests := map[time.Duration]string{
		time.Minute:      "1 минуту",
		2 * time.Minute:  "2 минуты",
		5 * time.Minute:  "5 минут",
		10 * time.Minute: "10 минут",
		11 * time.Minute: "11 минут",
		21 * time.Minute: "21 минуту",
		24 * time.Minute: "24 минуты",
	}
	for d, want := range tests {
		require.Equal(t, want, minutes(d))
	}
}
