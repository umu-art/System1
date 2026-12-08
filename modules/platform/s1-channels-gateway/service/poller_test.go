package service_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

const (
	workers = 5
	tick    = 10 * time.Millisecond
	waitFor = 2 * time.Second
	quiet   = 100 * time.Millisecond
)

// fakeDB подменяет базу: хранит активные каналы и состояние блокировки ведущего.
type fakeDB struct {
	sqlc.Querier
	mu       sync.Mutex
	active   []sqlc.ListActiveChannelsRow
	locked   bool
	pingErr  error
	connects int
	disabled []sqlc.DisableChannelParams
	removed  []uuid.UUID
	chats    map[uuid.UUID]sqlc.GetDialogChatRow
	chatErr  error
}

func (f *fakeDB) GetDialogChat(_ context.Context, dialogID *uuid.UUID) (sqlc.GetDialogChatRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.chatErr != nil {
		return sqlc.GetDialogChatRow{}, f.chatErr
	}
	chat, ok := f.chats[*dialogID]
	if !ok {
		return sqlc.GetDialogChatRow{}, pgx.ErrNoRows
	}
	return chat, nil
}

func (f *fakeDB) ListActiveChannels(_ context.Context) ([]sqlc.ListActiveChannelsRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.active), nil
}

func (f *fakeDB) DisableChannel(_ context.Context, arg sqlc.DisableChannelParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabled = append(f.disabled, arg)
	f.active = slices.DeleteFunc(f.active, func(r sqlc.ListActiveChannelsRow) bool {
		return r.ID == arg.ID && bytes.Equal(r.Token, arg.Token)
	})
	return nil
}

func (f *fakeDB) TryLockPollers(_ context.Context, _ int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked, nil
}

func (f *fakeDB) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pingErr
}

func (f *fakeDB) connect(_ context.Context) (sqlc.Querier, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connects++
	return f, func() {}, nil
}

func (f *fakeDB) set(fn func(f *fakeDB)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeDB) connectCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connects
}

func (f *fakeDB) disabledCalls() []sqlc.DisableChannelParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.disabled)
}

// fakeOwners подменяет сервис владельцев: сервисы из removed удалены, err — ответ при сбое.
type fakeOwners struct {
	mu      sync.Mutex
	removed map[uuid.UUID]bool
	err     error
}

func (f *fakeOwners) GetService(_ context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return ownersapi.ServiceDto{}, f.err
	}
	if f.removed[id] {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	return ownersapi.ServiceDto{Id: id.String()}, nil
}

func (f *fakeOwners) set(fn func(f *fakeOwners)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

// remove удаляет канал из активных, как Channel.Delete, и запоминает, какие каналы удалены.
func (f *fakeDB) remove(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, id)
	f.active = slices.DeleteFunc(f.active, func(r sqlc.ListActiveChannelsRow) bool { return r.ID == id })
	return nil
}

func (f *fakeDB) removedCalls() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removed)
}

type getUpdatesCall struct {
	token  string
	offset int64
}

// fakePolling подменяет Bot API: отдаёт заданные события, а без них ждёт, как long polling, пока не отменят ctx.
type fakePolling struct {
	service.Telegram
	mu        sync.Mutex
	updates   map[string][]telegram.Update
	invalid   map[string]bool
	calls     []getUpdatesCall
	cancelled map[string]int
	sent      []sendCall
	sentFiles []sendFileCall
	sendErrs  []error
}

func newFakePolling() *fakePolling {
	return &fakePolling{updates: map[string][]telegram.Update{}, invalid: map[string]bool{}, cancelled: map[string]int{}}
}

func (f *fakePolling) GetUpdates(ctx context.Context, token string, offset int64) ([]telegram.Update, error) {
	f.mu.Lock()
	f.calls = append(f.calls, getUpdatesCall{token: token, offset: offset})
	if f.invalid[token] {
		f.mu.Unlock()
		return nil, apperr.Invalid("invalid token")
	}
	var pending []telegram.Update
	for _, u := range f.updates[token] {
		if u.UpdateID >= offset {
			pending = append(pending, u)
		}
	}
	f.mu.Unlock()
	if len(pending) > 0 {
		return pending, nil
	}
	<-ctx.Done()
	f.mu.Lock()
	f.cancelled[token]++
	f.mu.Unlock()
	return nil, ctx.Err()
}

func (f *fakePolling) callsWith(token string) []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var offsets []int64
	for _, c := range f.calls {
		if c.token == token {
			offsets = append(offsets, c.offset)
		}
	}
	return offsets
}

func (f *fakePolling) cancelledWith(token string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelled[token]
}

// fakeHandler запоминает обработанные события и может заданное число раз вернуть ошибку err.
// Если задан before, он вызывается перед обработкой каждого события.
type fakeHandler struct {
	before     func(ctx context.Context, u telegram.Update)
	mu         sync.Mutex
	failures   int
	err        error
	attempts   []int64
	requestIDs []string
}

func (f *fakeHandler) handle(ctx context.Context, _ uuid.UUID, _ string, u telegram.Update) error {
	if f.before != nil {
		f.before(ctx, u)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts = append(f.attempts, u.UpdateID)
	f.requestIDs = append(f.requestIDs, httpx.RequestID(ctx))
	if f.failures > 0 {
		f.failures--
		if f.err != nil {
			return f.err
		}
		return errors.New("handle failed")
	}
	return nil
}

func (f *fakeHandler) handledRequestIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requestIDs)
}

func (f *fakeHandler) handled() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.attempts)
}

type pollersEnv struct {
	db       *fakeDB
	tg       *fakePolling
	handler  *fakeHandler
	owners   *fakeOwners
	box      *secret.Box
	consumer *fakeConsumer
	reports  *fakeReports
	files    *fakeStoredFiles
}

func newPollersEnv(t *testing.T) *pollersEnv {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := secret.New(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	return &pollersEnv{
		db:       &fakeDB{locked: true, chats: map[uuid.UUID]sqlc.GetDialogChatRow{}},
		tg:       newFakePolling(),
		handler:  &fakeHandler{},
		owners:   &fakeOwners{removed: map[uuid.UUID]bool{}},
		box:      box,
		consumer: newFakeConsumer(),
		reports:  &fakeReports{},
		files:    &fakeStoredFiles{files: map[uuid.UUID]filesapi.FileDto{}},
	}
}

// channel добавляет активный канал с токеном и возвращает его id и зашифрованный токен.
func (e *pollersEnv) channel(t *testing.T, token string) (uuid.UUID, []byte) {
	t.Helper()
	return e.serviceChannel(t, uuid.New(), token)
}

// serviceChannel добавляет активный канал сервиса serviceID.
func (e *pollersEnv) serviceChannel(t *testing.T, serviceID uuid.UUID, token string) (uuid.UUID, []byte) {
	t.Helper()
	id := uuid.New()
	encrypted, err := e.box.Encrypt(token)
	require.NoError(t, err)
	e.db.set(func(f *fakeDB) {
		f.active = append(f.active, sqlc.ListActiveChannelsRow{ID: id, ServiceID: serviceID, Token: encrypted})
	})
	return id, encrypted
}

// run запускает Pollers и останавливает их в конце теста, проверяя, что Run завершился без ошибки.
func (e *pollersEnv) run(t *testing.T) {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	out := service.NewOutbound(e.db, e.tg, e.reports, e.files, e.consumer, log, tick)
	p := service.NewPollers(e.db, e.tg, e.box, e.handler.handle, out, e.owners, e.db.remove, e.db.connect, log, tick, tick, workers)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(waitFor):
			t.Fatal("pollers did not stop")
		}
	})
}

func TestPollersWithoutLockDoNotPoll(t *testing.T) {
	env := newPollersEnv(t)
	env.db.locked = false
	env.channel(t, "token-1")

	env.run(t)

	require.Never(t, func() bool { return len(env.tg.callsWith("token-1")) > 0 }, quiet, tick)
}

func TestPollersHandleUpdatesInOrder(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{{UpdateID: 7}, {UpdateID: 8}}

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 9) }, waitFor, tick)
	require.Equal(t, []int64{0, 9}, env.tg.callsWith("token-1"))
	require.Equal(t, []int64{7, 8}, env.handler.handled())
}

func TestPollersRetrySameUpdateAfterFailure(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{{UpdateID: 7}, {UpdateID: 8}}
	env.handler.failures = 2

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 9) }, waitFor, tick)
	require.Equal(t, []int64{7, 7, 7, 8}, env.handler.handled())
}

func TestPollersSkipUpdateAfterRetries(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{{UpdateID: 7}, {UpdateID: 8}}
	env.handler.failures = 5

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 9) }, waitFor, tick)
	require.Equal(t, []int64{7, 7, 7, 7, 7, 8}, env.handler.handled())
}

// chatUpdate — событие с сообщением в чате chatID.
func chatUpdate(id, chatID int64) telegram.Update {
	return telegram.Update{UpdateID: id, Message: &telegram.Message{Chat: telegram.Chat{ID: chatID}}}
}

func TestPollersHandleChatsInParallel(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{chatUpdate(1, 100), chatUpdate(2, 200), chatUpdate(3, 100)}
	// Событие 1 ждёт, пока обработают событие 2 из другого чата: так проверяется, что чаты не ждут друг друга.
	second := make(chan struct{})
	env.handler.before = func(ctx context.Context, u telegram.Update) {
		switch u.UpdateID {
		case 1:
			select {
			case <-second:
			case <-ctx.Done():
			}
		case 2:
			close(second)
		}
	}

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 4) }, waitFor, tick)
	require.Equal(t, []int64{0, 4}, env.tg.callsWith("token-1"))
	require.Equal(t, []int64{2, 1, 3}, env.handler.handled())
}

func TestPollersKeepRequestIDAcrossRetries(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{{UpdateID: 7}, {UpdateID: 8}}
	env.handler.failures = 1

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 9) }, waitFor, tick)
	ids := env.handler.handledRequestIDs()
	require.Len(t, ids, 3)
	require.NotEmpty(t, ids[0])
	require.Equal(t, ids[0], ids[1])
	require.NotEqual(t, ids[1], ids[2])
}

func TestPollersSkipUpdateWithPermanentError(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.tg.updates["token-1"] = []telegram.Update{{UpdateID: 7}, {UpdateID: 8}}
	env.handler.failures = 1
	env.handler.err = apperr.Invalid("create message: status 400")

	env.run(t)

	require.Eventually(t, func() bool { return slices.Contains(env.tg.callsWith("token-1"), 9) }, waitFor, tick)
	require.Equal(t, []int64{7, 8}, env.handler.handled())
}

func TestPollersStopRemovedChannel(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.run(t)
	require.Eventually(t, func() bool { return len(env.tg.callsWith("token-1")) == 1 }, waitFor, tick)

	env.db.set(func(f *fakeDB) { f.active = nil })

	require.Eventually(t, func() bool { return env.tg.cancelledWith("token-1") == 1 }, waitFor, tick)
	require.Never(t, func() bool { return len(env.tg.callsWith("token-1")) > 1 }, quiet, tick)
}

func TestPollersRemoveChannelsOfRemovedService(t *testing.T) {
	env := newPollersEnv(t)
	removedService, liveService := uuid.New(), uuid.New()
	id1, _ := env.serviceChannel(t, removedService, "token-1")
	id2, _ := env.serviceChannel(t, removedService, "token-2")
	env.serviceChannel(t, liveService, "token-3")
	env.run(t)
	require.Eventually(t, func() bool {
		return len(env.tg.callsWith("token-1")) == 1 && len(env.tg.callsWith("token-2")) == 1 && len(env.tg.callsWith("token-3")) == 1
	}, waitFor, tick)

	env.owners.set(func(f *fakeOwners) { f.removed[removedService] = true })

	require.Eventually(t, func() bool {
		return env.tg.cancelledWith("token-1") == 1 && env.tg.cancelledWith("token-2") == 1
	}, waitFor, tick)
	require.ElementsMatch(t, []uuid.UUID{id1, id2}, env.db.removedCalls())
	require.Never(t, func() bool { return env.tg.cancelledWith("token-3") > 0 }, quiet, tick)
}

func TestPollersKeepPollingWhenOwnersFails(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.owners.err = errors.New("owners unavailable")

	env.run(t)

	require.Eventually(t, func() bool { return len(env.tg.callsWith("token-1")) == 1 }, waitFor, tick)
	require.Never(t, func() bool { return env.tg.cancelledWith("token-1") > 0 }, quiet, tick)
	require.Empty(t, env.db.removedCalls())
}

func TestPollersRestartWithNewToken(t *testing.T) {
	env := newPollersEnv(t)
	id, _ := env.channel(t, "token-1")
	env.run(t)
	require.Eventually(t, func() bool { return len(env.tg.callsWith("token-1")) == 1 }, waitFor, tick)

	encrypted, err := env.box.Encrypt("token-2")
	require.NoError(t, err)
	env.db.set(func(f *fakeDB) { f.active = []sqlc.ListActiveChannelsRow{{ID: id, Token: encrypted}} })

	require.Eventually(t, func() bool { return len(env.tg.callsWith("token-2")) == 1 }, waitFor, tick)
	require.Equal(t, 1, env.tg.cancelledWith("token-1"))
}

func TestPollersDisableChannelWithInvalidToken(t *testing.T) {
	env := newPollersEnv(t)
	id, encrypted := env.channel(t, "token-1")
	env.tg.invalid["token-1"] = true

	env.run(t)

	require.Eventually(t, func() bool { return len(env.db.disabledCalls()) == 1 }, waitFor, tick)
	require.Equal(t, []sqlc.DisableChannelParams{{ID: id, Token: encrypted}}, env.db.disabledCalls())
	require.Never(t, func() bool { return len(env.tg.callsWith("token-1")) > 1 }, quiet, tick)
}

func TestPollersStopAndReconnectWhenLockConnectionLost(t *testing.T) {
	env := newPollersEnv(t)
	env.channel(t, "token-1")
	env.run(t)
	require.Eventually(t, func() bool { return len(env.tg.callsWith("token-1")) == 1 }, waitFor, tick)

	env.db.set(func(f *fakeDB) { f.pingErr = errors.New("connection lost") })

	require.Eventually(t, func() bool { return env.tg.cancelledWith("token-1") == 1 }, waitFor, tick)
	require.Eventually(t, func() bool { return env.db.connectCount() > 1 }, waitFor, tick)
}
