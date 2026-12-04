package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

const (
	senderName   = "System1"
	loginSubject = "Код входа в System1"
	loginText    = "Ваш код входа: %s\n\nКод действует %s и сработает только один раз.\n" +
		"Если вы не запрашивали код, просто проигнорируйте это письмо: без кода в аккаунт никто не войдёт. Никому не сообщайте код.\n\n" +
		"System1 — no-code платформа для диалоговых сервисов с AI-агентами.\nhttps://system1.pro\n"
)

//go:embed login_code.html
var loginHTML string

// loginTpl разбирается один раз при старте: шаблон встроен в бинарник и не меняется.
var loginTpl = template.Must(template.New("login_code").Parse(loginHTML))

// Sender отправляет письма через SMTP-сервер с TLS с первого байта (порт 465) от имени ящика, под которым входит.
type Sender struct {
	host     string
	port     string
	password string
	from     netmail.Address
}

func NewSender(host, port, username, password string) *Sender {
	return &Sender{
		host:     host,
		port:     port,
		password: password,
		from:     netmail.Address{Name: senderName, Address: username},
	}
}

// SendLoginCode отправляет на адрес to письмо с кодом входа, который действует ttl.
func (s *Sender) SendLoginCode(ctx context.Context, to, code string, ttl time.Duration) error {
	msg, err := s.loginMessage(to, code, ttl, time.Now())
	if err != nil {
		return err
	}
	return s.send(ctx, to, msg)
}

// loginMessage собирает письмо с кодом входа: текстовая и HTML-версии в multipart/alternative.
func (s *Sender) loginMessage(to, code string, ttl time.Duration, now time.Time) ([]byte, error) {
	duration := minutes(ttl)
	var html bytes.Buffer
	if err := loginTpl.Execute(&html, struct{ Code, Duration string }{code, duration}); err != nil {
		return nil, fmt.Errorf("render login code template: %w", err)
	}

	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	if err := writePart(parts, "text/plain", fmt.Sprintf(loginText, code, duration)); err != nil {
		return nil, err
	}
	if err := writePart(parts, "text/html", html.String()); err != nil {
		return nil, err
	}
	if err := parts.Close(); err != nil {
		return nil, fmt.Errorf("close multipart: %w", err)
	}

	id, err := s.messageID()
	if err != nil {
		return nil, err
	}
	var msg bytes.Buffer
	headers := []string{
		"From: " + s.from.String(),
		"To: " + (&netmail.Address{Address: to}).String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", loginSubject),
		"Date: " + now.Format(time.RFC1123Z),
		"Message-ID: " + id,
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + parts.Boundary(),
	}
	msg.WriteString(strings.Join(headers, "\r\n") + "\r\n\r\n")
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}

func writePart(parts *multipart.Writer, contentType, content string) error {
	w, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {contentType + "; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return fmt.Errorf("create %s part: %w", contentType, err)
	}
	qp := quotedprintable.NewWriter(w)
	if _, err := io.WriteString(qp, content); err != nil {
		return fmt.Errorf("write %s part: %w", contentType, err)
	}
	if err := qp.Close(); err != nil {
		return fmt.Errorf("close %s part: %w", contentType, err)
	}
	return nil
}

// messageID создаёт уникальный Message-ID в домене отправителя.
func (s *Sender) messageID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("message id: %w", err)
	}
	domain := s.from.Address[strings.LastIndex(s.from.Address, "@")+1:]
	return "<" + hex.EncodeToString(b) + "@" + domain + ">", nil
}

// send передаёт письмо SMTP-серверу и укладывается в срок ctx.
func (s *Sender) send(ctx context.Context, to string, msg []byte) error {
	dialer := &tls.Dialer{Config: &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.host, s.port))
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			_ = conn.Close()
			return fmt.Errorf("set smtp deadline: %w", err)
		}
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp hello: %w", err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Auth(smtp.PlainAuth("", s.from.Address, s.password, s.host)); err != nil {
		return fmt.Errorf("smtp auth: %w", err)
	}
	if err := c.Mail(s.from.Address); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("smtp write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp end data: %w", err)
	}
	if err := c.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

// minutes пишет срок в минутах по-русски: «1 минуту», «2 минуты», «10 минут».
func minutes(d time.Duration) string {
	n := int(d / time.Minute)
	word := "минут"
	switch {
	case n%100 >= 11 && n%100 <= 14:
	case n%10 == 1:
		word = "минуту"
	case n%10 >= 2 && n%10 <= 4:
		word = "минуты"
	}
	return fmt.Sprintf("%d %s", n, word)
}
