package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/mq"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

type sendCall struct {
	token  string
	chatID int64
	text   string
}

// SendMessage запоминает отправку, отдаёт по очереди ошибки из sendErrs, а потом ID сообщения по номеру вызова.
func (f *fakePolling) SendMessage(_ context.Context, token string, chatID int64, text string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sendCall{token: token, chatID: chatID, text: text})
	if len(f.sendErrs) > 0 {
		err := f.sendErrs[0]
		f.sendErrs = f.sendErrs[1:]
		if err != nil {
			return 0, err
		}
	}
	return int64(1000 + len(f.sent)), nil
}

func (f *fakePolling) sentMessages() []sendCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

// fakeReports подменяет сервис диалогов: запоминает результаты отправки и отдаёт по очереди ошибки из errs.
type fakeReports struct {
	fakeInboundDialogs
	mu         sync.Mutex
	errs       []error
	reports    []dialogsapi.MessageDeliveryRequest
	requestIDs []string
}

func (f *fakeReports) ReportMessageDelivery(ctx context.Context, req dialogsapi.MessageDeliveryRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, req)
	f.requestIDs = append(f.requestIDs, httpx.RequestID(ctx))
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		return err
	}
	return nil
}

func (f *fakeReports) got() []dialogsapi.MessageDeliveryRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reports)
}

func (f *fakeReports) gotRequestIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requestIDs)
}

// fakeDelivery — сообщение очереди, запоминает, подтвердили его или вернули.
type fakeDelivery struct {
	body      []byte
	requestID string
	mu        sync.Mutex
	acked     bool
	requeued  bool
}

func (d *fakeDelivery) Body() []byte      { return d.body }
func (d *fakeDelivery) RequestID() string { return d.requestID }

func (d *fakeDelivery) Ack() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.acked = true
	return nil
}

func (d *fakeDelivery) Requeue() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requeued = true
	return nil
}

func (d *fakeDelivery) isAcked() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.acked
}

// fakeConsumer подменяет RabbitMQ: отдаёт в handle сообщения, положенные через push.
type fakeConsumer struct {
	deliveries chan mq.Delivery
	mu         sync.Mutex
	calls      int
	queue      string
}

func newFakeConsumer() *fakeConsumer {
	return &fakeConsumer{deliveries: make(chan mq.Delivery, 10)}
}

func (f *fakeConsumer) Consume(ctx context.Context, queue string, _ int, handle func(mq.Delivery)) error {
	f.mu.Lock()
	f.calls++
	f.queue = queue
	f.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return nil
		case d := <-f.deliveries:
			handle(d)
		}
	}
}

func (f *fakeConsumer) consumeCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// reply кладёт в очередь ответ в диалог и возвращает его ID и сообщение очереди.
func (e *pollersEnv) reply(t *testing.T, dialogID uuid.UUID, text string) (uuid.UUID, *fakeDelivery) {
	t.Helper()
	id := uuid.New()
	body, err := json.Marshal(mq.OutboundMessage{MessageID: id.String(), DialogID: dialogID.String(), Text: text})
	require.NoError(t, err)
	d := &fakeDelivery{body: body}
	e.consumer.deliveries <- d
	return id, d
}

// dialog связывает новый диалог с чатом канала.
func (e *pollersEnv) dialog(channelID uuid.UUID, chatID int64) uuid.UUID {
	id := uuid.New()
	e.db.set(func(f *fakeDB) {
		f.chats[id] = sqlc.GetDialogChatRow{ChannelID: channelID, ExternalChatID: strconv.FormatInt(chatID, 10)}
	})
	return id
}

func sent(id uuid.UUID, externalID string) dialogsapi.MessageDeliveryRequest {
	return dialogsapi.MessageDeliveryRequest{MessageId: id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_SENT, ExternalId: externalID}
}

func failed(id uuid.UUID) dialogsapi.MessageDeliveryRequest {
	return dialogsapi.MessageDeliveryRequest{MessageId: id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_FAILED}
}

func TestOutboundSendReplyThroughChannelBot(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	env.run(t)

	first, d1 := env.reply(t, dialogID, "Здравствуйте")
	second, d2 := env.reply(t, dialogID, "Чем помочь?")

	require.Eventually(t, func() bool { return d1.isAcked() && d2.isAcked() }, waitFor, tick)
	require.Equal(t, mq.QueueOutbound, env.consumer.queue)
	require.Equal(t, []sendCall{
		{token: "token-1", chatID: 100, text: "Здравствуйте"},
		{token: "token-1", chatID: 100, text: "Чем помочь?"},
	}, env.tg.sentMessages())
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{sent(first, "1001"), sent(second, "1002")}, env.reports.got())
}

func TestOutboundContinuesRequestID(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	env.run(t)

	body, err := json.Marshal(mq.OutboundMessage{MessageID: uuid.NewString(), DialogID: dialogID.String(), Text: "Здравствуйте"})
	require.NoError(t, err)
	d := &fakeDelivery{body: body, requestID: "req-1"}
	env.consumer.deliveries <- d

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Equal(t, []string{"req-1"}, env.reports.gotRequestIDs())
}

func TestOutboundWithoutLockDoNotConsume(t *testing.T) {
	env := newPollersEnv(t)
	env.db.locked = false

	env.run(t)

	require.Never(t, func() bool { return env.consumer.consumeCalls() > 0 }, quiet, tick)
}

func TestOutboundReplyToDialogWithoutChat(t *testing.T) {
	env := newPollersEnv(t)
	env.run(t)

	id, d := env.reply(t, uuid.New(), "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Empty(t, env.tg.sentMessages())
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{failed(id)}, env.reports.got())
}

func TestOutboundReplyToChannelNotPolled(t *testing.T) {
	env := newPollersEnv(t)
	dialogID := env.dialog(uuid.New(), 100)
	env.run(t)

	id, d := env.reply(t, dialogID, "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Empty(t, env.tg.sentMessages())
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{failed(id)}, env.reports.got())
}

func TestOutboundSkipInvalidBody(t *testing.T) {
	env := newPollersEnv(t)
	env.run(t)

	d := &fakeDelivery{body: []byte(`not json`)}
	env.consumer.deliveries <- d

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Empty(t, env.reports.got())
}

func TestOutboundReportFailedWhenTelegramRefuses(t *testing.T) {
	tests := map[string]error{
		"бот заблокирован": &telegram.Error{Method: "sendMessage", Code: http.StatusForbidden, Description: "Forbidden: bot was blocked by the user"},
		"неверный токен":   apperr.Invalid("invalid token"),
	}
	for name, sendErr := range tests {
		t.Run(name, func(t *testing.T) {
			env := newPollersEnv(t)
			channelID, _ := env.channel(t, "token-1")
			dialogID := env.dialog(channelID, 100)
			env.tg.sendErrs = []error{sendErr}
			env.run(t)

			id, d := env.reply(t, dialogID, "Здравствуйте")

			require.Eventually(t, d.isAcked, waitFor, tick)
			require.Len(t, env.tg.sentMessages(), 1)
			require.Equal(t, []dialogsapi.MessageDeliveryRequest{failed(id)}, env.reports.got())
		})
	}
}

func TestOutboundRetrySendAfterTemporaryError(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	env.tg.sendErrs = []error{
		&telegram.Error{Method: "sendMessage", Code: http.StatusTooManyRequests},
		errors.New("connection reset"),
	}
	env.run(t)

	id, d := env.reply(t, dialogID, "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Len(t, env.tg.sentMessages(), 3)
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{sent(id, "1003")}, env.reports.got())
}

func TestOutboundStopSendAfterMaxAttempts(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	down := &telegram.Error{Method: "sendMessage", Code: http.StatusBadGateway}
	env.tg.sendErrs = []error{down, down, down}
	env.run(t)

	id, d := env.reply(t, dialogID, "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Len(t, env.tg.sentMessages(), 3)
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{failed(id)}, env.reports.got())
}

func TestOutboundRetryReportWithoutResending(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	env.reports.errs = []error{errors.New("connection refused"), errors.New("connection refused")}
	env.run(t)

	id, d := env.reply(t, dialogID, "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Len(t, env.tg.sentMessages(), 1)
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{sent(id, "1001"), sent(id, "1001"), sent(id, "1001")}, env.reports.got())
}

func TestOutboundAckWhenReportRejected(t *testing.T) {
	env := newPollersEnv(t)
	channelID, _ := env.channel(t, "token-1")
	dialogID := env.dialog(channelID, 100)
	env.reports.errs = []error{apperr.NotFound("report message delivery: status 404")}
	env.run(t)

	_, d := env.reply(t, dialogID, "Здравствуйте")

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Len(t, env.reports.got(), 1)
}

type sendFileCall struct {
	chatID  int64
	kind    string
	name    string
	caption string
	content string
}

// SendFile запоминает отправленный файл вместе с содержимым и отдаёт ID сообщения по номеру вызова.
func (f *fakePolling) SendFile(_ context.Context, _ string, chatID int64, file telegram.OutFile, caption string) (int64, error) {
	content, err := io.ReadAll(file.Body)
	if err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sentFiles = append(f.sentFiles, sendFileCall{chatID: chatID, kind: file.Kind, name: file.Name, caption: caption, content: string(content)})
	return int64(2000 + len(f.sentFiles)), nil
}

func (f *fakePolling) sentFileCalls() []sendFileCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sentFiles)
}

func (f *fakeDB) GetChannel(_ context.Context, id uuid.UUID) (sqlc.GetChannelRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.active {
		if r.ID == id {
			return sqlc.GetChannelRow{ID: id, ServiceID: r.ServiceID}, nil
		}
	}
	return sqlc.GetChannelRow{}, pgx.ErrNoRows
}

// fakeStoredFiles подменяет файловый сервис: отдаёт файлы из files, содержимое файла — его имя.
type fakeStoredFiles struct {
	service.Files
	mu    sync.Mutex
	files map[uuid.UUID]filesapi.FileDto
}

func (f *fakeStoredFiles) add(serviceID uuid.UUID, kind filesapi.FileKind, name string, size int64) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.files[id] = filesapi.FileDto{Id: id.String(), ServiceId: serviceID.String(), Kind: kind, Name: name, Size: size}
	return id
}

func (f *fakeStoredFiles) get(id, serviceID uuid.UUID) (filesapi.FileDto, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dto, ok := f.files[id]
	if !ok || dto.ServiceId != serviceID.String() {
		return filesapi.FileDto{}, apperr.NotFound("get file: status 404")
	}
	return dto, nil
}

func (f *fakeStoredFiles) GetFile(_ context.Context, id, serviceID uuid.UUID) (filesapi.FileDto, error) {
	return f.get(id, serviceID)
}

func (f *fakeStoredFiles) GetFileContent(_ context.Context, id, serviceID uuid.UUID) (io.ReadCloser, error) {
	dto, err := f.get(id, serviceID)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(strings.NewReader(dto.Name)), nil
}

// fileReply кладёт в очередь ответ с файлами.
func (e *pollersEnv) fileReply(t *testing.T, dialogID uuid.UUID, text string, fileIDs ...uuid.UUID) (uuid.UUID, *fakeDelivery) {
	t.Helper()
	id := uuid.New()
	msg := mq.OutboundMessage{MessageID: id.String(), DialogID: dialogID.String(), Text: text}
	for _, f := range fileIDs {
		msg.FileIDs = append(msg.FileIDs, f.String())
	}
	body, err := json.Marshal(msg)
	require.NoError(t, err)
	d := &fakeDelivery{body: body}
	e.consumer.deliveries <- d
	return id, d
}

func TestOutboundSendFilesWithCaption(t *testing.T) {
	env := newPollersEnv(t)
	serviceID := uuid.New()
	channelID, _ := env.serviceChannel(t, serviceID, "token-1")
	dialogID := env.dialog(channelID, 100)
	photo := env.files.add(serviceID, filesapi.FILEKIND_PHOTO, "receipt.jpg", 1000)
	doc := env.files.add(serviceID, filesapi.FILEKIND_DOCUMENT, "price.pdf", 2000)
	env.run(t)

	id, d := env.fileReply(t, dialogID, "Ваш чек и прайс", photo, doc)

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Empty(t, env.tg.sentMessages())
	require.Equal(t, []sendFileCall{
		{chatID: 100, kind: "photo", name: "receipt.jpg", caption: "Ваш чек и прайс", content: "receipt.jpg"},
		{chatID: 100, kind: "document", name: "price.pdf", content: "price.pdf"},
	}, env.tg.sentFileCalls())
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{sent(id, "2001")}, env.reports.got())
}

func TestOutboundSendLongTextBeforeFiles(t *testing.T) {
	env := newPollersEnv(t)
	serviceID := uuid.New()
	channelID, _ := env.serviceChannel(t, serviceID, "token-1")
	dialogID := env.dialog(channelID, 100)
	doc := env.files.add(serviceID, filesapi.FILEKIND_DOCUMENT, "price.pdf", 2000)
	env.run(t)
	text := strings.Repeat("а", 1025)

	id, d := env.fileReply(t, dialogID, text, doc)

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Equal(t, []sendCall{{token: "token-1", chatID: 100, text: text}}, env.tg.sentMessages())
	require.Equal(t, []sendFileCall{{chatID: 100, kind: "document", name: "price.pdf", content: "price.pdf"}}, env.tg.sentFileCalls())
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{sent(id, "1001")}, env.reports.got())
}

func TestOutboundSendLargePhotoAsDocument(t *testing.T) {
	env := newPollersEnv(t)
	serviceID := uuid.New()
	channelID, _ := env.serviceChannel(t, serviceID, "token-1")
	dialogID := env.dialog(channelID, 100)
	photo := env.files.add(serviceID, filesapi.FILEKIND_PHOTO, "plan.jpg", 11<<20)
	env.run(t)

	_, d := env.fileReply(t, dialogID, "", photo)

	require.Eventually(t, d.isAcked, waitFor, tick)
	require.Equal(t, []sendFileCall{{chatID: 100, kind: "document", name: "plan.jpg", content: "plan.jpg"}}, env.tg.sentFileCalls())
}

func TestOutboundReportFailedWhenFileCannotBeSent(t *testing.T) {
	serviceID := uuid.New()
	for name, fileID := range map[string]func(env *pollersEnv) uuid.UUID{
		"файла нет": func(_ *pollersEnv) uuid.UUID { return uuid.New() },
		"файл другого сервиса": func(env *pollersEnv) uuid.UUID {
			return env.files.add(uuid.New(), filesapi.FILEKIND_DOCUMENT, "a.pdf", 10)
		},
		"файл больше 50 МБ": func(env *pollersEnv) uuid.UUID {
			return env.files.add(serviceID, filesapi.FILEKIND_VIDEO, "a.mp4", 51<<20)
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newPollersEnv(t)
			channelID, _ := env.serviceChannel(t, serviceID, "token-1")
			dialogID := env.dialog(channelID, 100)
			file := fileID(env)
			env.run(t)

			id, d := env.fileReply(t, dialogID, "Файл", file)

			require.Eventually(t, d.isAcked, waitFor, tick)
			require.Empty(t, env.tg.sentFileCalls())
			require.Equal(t, []dialogsapi.MessageDeliveryRequest{failed(id)}, env.reports.got())
		})
	}
}
