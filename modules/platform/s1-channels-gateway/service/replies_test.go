package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/httpx"
	"system1/platform/internal/mq"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type repliesDB struct {
	sqlc.Querier
	chat    sqlc.GetDialogChatRow
	chatErr error
	stored  map[uuid.UUID]sqlc.CreateOutboxParams
}

func (f *repliesDB) GetDialogChat(_ context.Context, _ *uuid.UUID) (sqlc.GetDialogChatRow, error) {
	return f.chat, f.chatErr
}

func (f *repliesDB) CreateOutbox(_ context.Context, arg sqlc.CreateOutboxParams) (int64, error) {
	if _, ok := f.stored[arg.MessageID]; ok {
		return 0, nil
	}
	f.stored[arg.MessageID] = arg
	return 1, nil
}

type repliesDialogs struct {
	service.Dialogs
	reports    []dialogsapi.MessageDeliveryRequest
	requestIDs []string
}

func (f *repliesDialogs) ReportMessageDelivery(ctx context.Context, req dialogsapi.MessageDeliveryRequest) error {
	f.reports = append(f.reports, req)
	f.requestIDs = append(f.requestIDs, httpx.RequestID(ctx))
	return nil
}

type delivery struct {
	body    string
	outcome string
}

func (d *delivery) Body() []byte      { return []byte(d.body) }
func (d *delivery) RequestID() string { return "req-1" }
func (d *delivery) Ack() error        { d.outcome = "ack"; return nil }
func (d *delivery) Requeue() error    { d.outcome = "requeue"; return nil }

type consumer struct {
	deliveries []*delivery
	cancel     context.CancelFunc
}

func (c *consumer) Consume(_ context.Context, _ string, _ int, handle func(mq.Delivery)) error {
	for _, d := range c.deliveries {
		handle(d)
	}
	c.cancel()
	return nil
}

type repliesEnv struct {
	db      *repliesDB
	dialogs *repliesDialogs
	wakes   int
}

func newRepliesEnv() *repliesEnv {
	return &repliesEnv{
		db:      &repliesDB{chat: sqlc.GetDialogChatRow{ChannelID: uuid.New(), ExternalChatID: "42"}, stored: map[uuid.UUID]sqlc.CreateOutboxParams{}},
		dialogs: &repliesDialogs{},
	}
}

func (env *repliesEnv) run(t *testing.T, ds ...*delivery) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	c := &consumer{deliveries: ds, cancel: cancel}
	replies := service.NewReplies(env.db, env.dialogs, c, func() { env.wakes++ }, testutil.DiscardLog())
	require.NoError(t, replies.Run(ctx))
}

func replyBody(messageID uuid.UUID) string {
	return `{"messageId":"` + messageID.String() + `","dialogId":"` + uuid.NewString() + `","text":"Здравствуйте"}`
}

func TestRepliesStoresReply(t *testing.T) {
	env := newRepliesEnv()
	messageID := uuid.New()
	d := &delivery{body: replyBody(messageID)}

	env.run(t, d)

	require.Equal(t, "ack", d.outcome)
	require.Equal(t, 1, env.wakes)
	require.Equal(t, sqlc.CreateOutboxParams{
		MessageID:      messageID,
		ChannelID:      env.db.chat.ChannelID,
		ExternalChatID: "42",
		Payload:        []byte(d.body),
	}, env.db.stored[messageID])
	require.Empty(t, env.dialogs.reports)
}

func TestRepliesDeduplicates(t *testing.T) {
	env := newRepliesEnv()
	messageID := uuid.New()
	first, second := &delivery{body: replyBody(messageID)}, &delivery{body: replyBody(messageID)}

	env.run(t, first, second)

	require.Equal(t, "ack", first.outcome)
	require.Equal(t, "ack", second.outcome)
	require.Len(t, env.db.stored, 1)
	require.Equal(t, 1, env.wakes)
}

func TestRepliesDialogWithoutChat(t *testing.T) {
	env := newRepliesEnv()
	env.db.chatErr = pgx.ErrNoRows
	messageID := uuid.New()
	d := &delivery{body: replyBody(messageID)}

	env.run(t, d)

	require.Equal(t, "ack", d.outcome)
	require.Empty(t, env.db.stored)
	require.Zero(t, env.wakes)
	require.Equal(t, []dialogsapi.MessageDeliveryRequest{{
		MessageId: messageID.String(),
		Result:    dialogsapi.MESSAGEDELIVERYRESULT_FAILED,
	}}, env.dialogs.reports)
	require.Equal(t, []string{"req-1"}, env.dialogs.requestIDs)
}

func TestRepliesRequeuesOnDatabaseError(t *testing.T) {
	env := newRepliesEnv()
	env.db.chatErr = errors.New("connection refused")
	d := &delivery{body: replyBody(uuid.New())}

	env.run(t, d)

	require.Equal(t, "requeue", d.outcome)
	require.Empty(t, env.dialogs.reports)
}
