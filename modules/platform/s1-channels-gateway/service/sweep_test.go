package service_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type sweepDB struct {
	sqlc.Querier
	mu      sync.Mutex
	token   []byte
	ids     []uuid.UUID
	listErr error
	missing map[uuid.UUID]bool
	removed []uuid.UUID
	listed  int
}

func (f *sweepDB) ListRemovedServiceChannelIDs(context.Context) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listed++
	return f.ids, f.listErr
}

func (f *sweepDB) GetChannelBot(_ context.Context, id uuid.UUID) (sqlc.GetChannelBotRow, error) {
	if f.missing[id] {
		return sqlc.GetChannelBotRow{}, pgx.ErrNoRows
	}
	return sqlc.GetChannelBotRow{Platform: "telegram", Token: f.token}, nil
}

func (f *sweepDB) ListChannelDialogIDs(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{uuid.New()}, nil
}

func (f *sweepDB) RemoveChannel(_ context.Context, id uuid.UUID) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, id)
	return 1, nil
}

type sweepAdapter struct {
	messenger.Adapter
	mu        sync.Mutex
	failToken string
	deleted   []string
}

func (f *sweepAdapter) DeleteWebhook(_ context.Context, token, url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, url)
	if token == f.failToken {
		return errors.New("platform unavailable")
	}
	return nil
}

type sweepDialogs struct {
	service.Dialogs
	batches int
}

func (f *sweepDialogs) RemoveDialogs(context.Context, []uuid.UUID) error {
	f.batches++
	return nil
}

func sweepBox(t *testing.T) *secret.Box {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := secret.New(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	return box
}

func (f *sweepAdapter) deletedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.deleted)
}

func runSweep(t *testing.T, db *sweepDB, a *sweepAdapter, dialogs *sweepDialogs, box *secret.Box, until func() bool) {
	t.Helper()
	ch := service.NewChannel(db, service.Adapters{"telegram": a}, dialogs, nil, box, "stage.system1.pro")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- ch.Sweep(ctx, testutil.DiscardLog()) }()

	require.Eventually(t, until, time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
}

func TestSweepDeletesRemovedServiceChannels(t *testing.T) {
	box := sweepBox(t)
	token, err := box.Encrypt("bot-token")
	require.NoError(t, err)
	gone, first, second := uuid.New(), uuid.New(), uuid.New()
	db := &sweepDB{token: token, ids: []uuid.UUID{gone, first, second}, missing: map[uuid.UUID]bool{gone: true}}
	a := &sweepAdapter{}
	dialogs := &sweepDialogs{}

	runSweep(t, db, a, dialogs, box, func() bool { return a.deletedCount() == 2 })

	require.Equal(t, []uuid.UUID{first, second}, db.removed)
	require.Len(t, a.deleted, 2)
	require.Equal(t, 2, dialogs.batches)
}

func TestSweepContinuesAfterChannelError(t *testing.T) {
	box := sweepBox(t)
	token, err := box.Encrypt("bot-token")
	require.NoError(t, err)
	db := &sweepDB{token: token, ids: []uuid.UUID{uuid.New(), uuid.New()}}
	a := &sweepAdapter{failToken: "bot-token"}

	runSweep(t, db, a, &sweepDialogs{}, box, func() bool { return a.deletedCount() == 2 })

	require.Len(t, a.deleted, 2)
	require.Empty(t, db.removed)
}

func TestSweepListError(t *testing.T) {
	db := &sweepDB{listErr: errors.New("connection refused")}
	a := &sweepAdapter{}

	runSweep(t, db, a, &sweepDialogs{}, sweepBox(t), func() bool {
		db.mu.Lock()
		defer db.mu.Unlock()
		return db.listed == 1
	})

	require.Empty(t, a.deleted)
}
