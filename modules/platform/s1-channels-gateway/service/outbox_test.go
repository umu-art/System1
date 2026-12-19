package service_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const outboxToken = "123456789:bot-token"

type outboxDB struct {
	sqlc.Querier
	serviceID  uuid.UUID
	token      []byte
	channelErr error
	sent       []sqlc.SetOutboxSentExternalIDParams
	gaveUp     []sqlc.SetOutboxSendFailedParams
	disabled   []sqlc.DisableChannelParams
	saveErr    error
	leaseLost  bool
}

func (f *outboxDB) saved() (int64, error) {
	if f.saveErr != nil || f.leaseLost {
		return 0, f.saveErr
	}
	return 1, nil
}

func (f *outboxDB) GetOutboxChannel(_ context.Context, _ uuid.UUID) (sqlc.GetOutboxChannelRow, error) {
	return sqlc.GetOutboxChannelRow{ServiceID: f.serviceID, Platform: "telegram", Token: f.token}, f.channelErr
}

func (f *outboxDB) SetOutboxSentExternalID(_ context.Context, arg sqlc.SetOutboxSentExternalIDParams) (int64, error) {
	f.sent = append(f.sent, arg)
	return f.saved()
}

func (f *outboxDB) SetOutboxSendFailed(_ context.Context, arg sqlc.SetOutboxSendFailedParams) (int64, error) {
	f.gaveUp = append(f.gaveUp, arg)
	return f.saved()
}

func (f *outboxDB) DisableChannel(_ context.Context, arg sqlc.DisableChannelParams) error {
	f.disabled = append(f.disabled, arg)
	return nil
}

type outboxDialogs struct {
	service.Dialogs
	reports   []dialogsapi.MessageDeliveryRequest
	reportErr error
}

func (f *outboxDialogs) ReportMessageDelivery(_ context.Context, req dialogsapi.MessageDeliveryRequest) error {
	f.reports = append(f.reports, req)
	return f.reportErr
}

type outboxFiles struct {
	service.Files
}

func (f *outboxFiles) GetFile(_ context.Context, id, _ uuid.UUID) (filesapi.FileDto, error) {
	return filesapi.FileDto{Id: id.String(), Kind: filesapi.FILEKIND_PHOTO, Name: "cat.jpg", Size: 3}, nil
}

func (f *outboxFiles) GetFileContent(_ context.Context, _, _ uuid.UUID) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("cat")), nil
}

type outboxAdapter struct {
	messenger.Adapter
	replies []messenger.Reply
	content []string
	err     error
}

func (f *outboxAdapter) SendReply(ctx context.Context, token, chatID string, r messenger.Reply) (string, error) {
	if token != outboxToken || chatID != "42" {
		return "", errors.New("wrong chat")
	}
	f.replies = append(f.replies, r)
	for _, file := range r.Files {
		body, err := file.Open(ctx)
		if err != nil {
			return "", err
		}
		b, err := io.ReadAll(body)
		if err != nil {
			return "", err
		}
		f.content = append(f.content, string(b))
	}
	if f.err != nil {
		return "", f.err
	}
	return "77", nil
}

var outboxOwner = uuid.New()

type outboxEnv struct {
	db      *outboxDB
	dialogs *outboxDialogs
	adapter *outboxAdapter
	outbox  *service.Outbox
	row     sqlc.ClaimOutboxRow
}

func newOutboxEnv(t *testing.T) *outboxEnv {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := secret.New(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	token, err := box.Encrypt(outboxToken)
	require.NoError(t, err)
	env := &outboxEnv{
		db:      &outboxDB{serviceID: uuid.New(), token: token},
		dialogs: &outboxDialogs{},
		adapter: &outboxAdapter{},
		row: sqlc.ClaimOutboxRow{
			ID:             1,
			Created:        time.Now(),
			MessageID:      uuid.New(),
			ChannelID:      uuid.New(),
			ExternalChatID: "42",
			Payload:        []byte(`{"messageId":"m","dialogId":"d","text":"Здравствуйте"}`),
		},
	}
	env.outbox = service.NewOutbox(env.db, messenger.Adapters{"telegram": env.adapter}, env.dialogs, &outboxFiles{}, box, testutil.DiscardLog())
	return env
}

func (env *outboxEnv) handle(t *testing.T) error {
	t.Helper()
	return env.handleCtx(t.Context())
}

func (env *outboxEnv) handleCtx(ctx context.Context) error {
	return env.outbox.Execute(ctx, service.OutboxJob{ID: env.row.ID, Attempts: int(env.row.Attempts), Owner: outboxOwner, Row: env.row})
}

func (env *outboxEnv) gaveUp() []sqlc.SetOutboxSendFailedParams {
	return []sqlc.SetOutboxSendFailedParams{{ID: env.row.ID, LockedBy: outboxOwner}}
}

func (env *outboxEnv) failed() []dialogsapi.MessageDeliveryRequest {
	return []dialogsapi.MessageDeliveryRequest{{MessageId: env.row.MessageID.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_FAILED}}
}

func TestOutboxSendsReply(t *testing.T) {
	env := newOutboxEnv(t)
	fileID := uuid.New()
	env.row.Payload = []byte(`{"messageId":"m","dialogId":"d","text":"Здравствуйте","fileIds":["` + fileID.String() + `"]}`)

	require.NoError(t, env.handle(t))

	require.Len(t, env.adapter.replies, 1)
	r := env.adapter.replies[0]
	require.Equal(t, "Здравствуйте", r.Text)
	require.Len(t, r.Files, 1)
	require.Equal(t, messenger.KindPhoto, r.Files[0].Kind)
	require.Equal(t, "cat.jpg", r.Files[0].Name)
	require.Equal(t, int64(3), r.Files[0].Size)
	require.Equal(t, []string{"cat"}, env.adapter.content)
	external := "77"
	require.Equal(t, []sqlc.SetOutboxSentExternalIDParams{{ID: 1, LockedBy: outboxOwner, SentExternalID: &external}}, env.db.sent)
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{{
		MessageId:  env.row.MessageID.String(),
		Result:     dialogsapi.MESSAGEDELIVERYRESULT_SENT,
		ExternalId: "77",
	}}, env.dialogs.reports)
}

func TestOutboxSendsButtons(t *testing.T) {
	env := newOutboxEnv(t)
	env.row.Payload = []byte(`{"messageId":"m","dialogId":"d","text":"Выберите","buttons":[{"text":"Да","command":"/yes"},{"text":"Сайт","url":"https://example.com"}]}`)

	require.NoError(t, env.handle(t))

	require.Len(t, env.adapter.replies, 1)
	require.Equal(t, []messenger.Button{
		{Text: "Да", Command: "/yes"},
		{Text: "Сайт", URL: "https://example.com"},
	}, env.adapter.replies[0].Buttons)
}

func TestOutboxOnlyRetriesReport(t *testing.T) {
	env := newOutboxEnv(t)
	external := "77"
	env.row.SentExternalID = &external
	env.row.Created = time.Now().Add(-time.Hour)

	require.NoError(t, env.handle(t))

	require.Empty(t, env.adapter.replies)
	require.Equal(t, dialogsapi.MESSAGEDELIVERYRESULT_SENT, env.dialogs.reports[0].Result)
	require.Equal(t, "77", env.dialogs.reports[0].ExternalId)
}

func TestOutboxInvalidTokenDisablesChannel(t *testing.T) {
	env := newOutboxEnv(t)
	env.adapter.err = &messenger.Error{Status: http.StatusUnauthorized, Message: "telegram sendMessage: Unauthorized"}

	require.NoError(t, env.handle(t))

	require.Len(t, env.db.disabled, 1)
	require.Equal(t, env.db.token, env.db.disabled[0].Token)
	require.Equal(t, env.failed(), env.dialogs.reports)
}

func TestOutboxForbiddenKeepsChannel(t *testing.T) {
	env := newOutboxEnv(t)
	env.adapter.err = &messenger.Error{Status: http.StatusForbidden, Message: "telegram sendMessage: Forbidden"}

	require.NoError(t, env.handle(t))

	require.Empty(t, env.db.disabled)
	require.Equal(t, env.failed(), env.dialogs.reports)
}

func TestOutboxChannelGone(t *testing.T) {
	env := newOutboxEnv(t)
	env.db.channelErr = pgx.ErrNoRows

	require.NoError(t, env.handle(t))

	require.Empty(t, env.adapter.replies)
	require.Equal(t, env.failed(), env.dialogs.reports)
}

func TestOutboxRetriesSend(t *testing.T) {
	env := newOutboxEnv(t)
	env.row.Attempts = 2
	env.adapter.err = &messenger.Error{Status: http.StatusBadGateway, Message: "telegram sendMessage: Bad Gateway"}

	err := env.handle(t)

	require.Error(t, err)
	require.Empty(t, env.dialogs.reports)
	var after *worker.RetryAfterError
	require.ErrorAs(t, err, &after)
	require.Equal(t, 4*time.Second, after.Delay)
}

func TestOutboxSendsOldReply(t *testing.T) {
	env := newOutboxEnv(t)
	env.row.Created = time.Now().Add(-10 * time.Minute)

	require.NoError(t, env.handle(t))

	require.Len(t, env.adapter.replies, 1)
	require.Empty(t, env.db.gaveUp)
}

func TestOutboxAttemptsUsedUp(t *testing.T) {
	for name, tc := range map[string]struct {
		attempts int32
		err      error
		sends    int
	}{
		"interrupted attempts used up": {attempts: 5},
		"failed attempts used up":      {attempts: 4, err: errors.New("connection refused"), sends: 1},
	} {
		t.Run(name, func(t *testing.T) {
			env := newOutboxEnv(t)
			env.row.Attempts = tc.attempts
			env.adapter.err = tc.err

			require.NoError(t, env.handle(t))

			require.Len(t, env.adapter.replies, tc.sends)
			require.Equal(t, env.gaveUp(), env.db.gaveUp)
			require.Equal(t, env.failed(), env.dialogs.reports)
		})
	}
}

func TestOutboxCancelledSend(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		gaveUp bool
	}{
		"maybe sent is given up": {err: fmt.Errorf("%w: context canceled", messenger.ErrMaybeSent), gaveUp: true},
		"not sent is released":   {err: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			env := newOutboxEnv(t)
			env.adapter.err = tc.err
			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			err := env.handleCtx(ctx)

			if tc.gaveUp {
				require.NoError(t, err)
				require.Equal(t, env.gaveUp(), env.db.gaveUp)
				require.Equal(t, env.failed(), env.dialogs.reports)
				return
			}
			require.Error(t, err)
			require.Empty(t, env.db.gaveUp)
			require.Empty(t, env.dialogs.reports)
		})
	}
}

func TestOutboxResultNotSaved(t *testing.T) {
	env := newOutboxEnv(t)
	env.db.saveErr = errors.New("db unavailable")
	env.dialogs.reportErr = errors.New("connection refused")

	err := env.handle(t)

	var stop *worker.StopError
	require.ErrorAs(t, err, &stop)
	require.Len(t, env.adapter.replies, 1)
}

func TestOutboxLeaseLostSkipsReport(t *testing.T) {
	env := newOutboxEnv(t)
	env.db.leaseLost = true

	require.NoError(t, env.handle(t))

	require.Len(t, env.db.sent, 1)
	require.Empty(t, env.dialogs.reports)
}

func TestOutboxGiveUpIsNotResent(t *testing.T) {
	env := newOutboxEnv(t)
	env.adapter.err = fmt.Errorf("%w: connection reset", messenger.ErrMaybeSent)
	env.dialogs.reportErr = errors.New("connection refused")

	err := env.handle(t)

	require.Error(t, err)
	var stop *worker.StopError
	require.False(t, errors.As(err, &stop))
	require.Equal(t, env.gaveUp(), env.db.gaveUp)

	env.row.SendFailed = true
	env.row.Attempts = 1
	env.dialogs.reportErr = nil
	require.NoError(t, env.handle(t))

	require.Len(t, env.adapter.replies, 1)
	require.Equal(t, append(env.failed(), env.failed()...), env.dialogs.reports)
}

func TestOutboxReportRetry(t *testing.T) {
	env := newOutboxEnv(t)
	env.dialogs.reportErr = errors.New("connection refused")

	err := env.handle(t)

	var after *worker.RetryAfterError
	require.ErrorAs(t, err, &after)
	require.Equal(t, 5*time.Second, after.Delay)

	external := "7"
	env.row.SentExternalID = &external
	err = env.handle(t)

	require.Error(t, err)
	require.False(t, errors.As(err, &after))
	var stop *worker.StopError
	require.False(t, errors.As(err, &stop))
}

func TestOutboxReportRejected(t *testing.T) {
	env := newOutboxEnv(t)
	env.dialogs.reportErr = apperr.NotFound("message not found")

	require.NoError(t, env.handle(t))
}
