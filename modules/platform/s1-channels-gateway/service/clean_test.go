package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type cleanDB struct {
	sqlc.Querier
	mu     sync.Mutex
	inbox  []float64
	outbox []float64
}

func (f *cleanDB) DeleteProcessedInbox(_ context.Context, keepSeconds float64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inbox = append(f.inbox, keepSeconds)
	return 0, nil
}

func (f *cleanDB) DeleteProcessedOutbox(_ context.Context, keepSeconds float64) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outbox = append(f.outbox, keepSeconds)
	return 0, nil
}

func TestCleanDeletesProcessedOlderThanDay(t *testing.T) {
	db := &cleanDB{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- service.Clean(ctx, db, testutil.DiscardLog()) }()

	require.Eventually(t, func() bool {
		db.mu.Lock()
		defer db.mu.Unlock()
		return len(db.outbox) == 1
	}, time.Second, 5*time.Millisecond)
	cancel()

	require.NoError(t, <-done)
	require.Equal(t, []float64{86400}, db.inbox)
	require.Equal(t, []float64{86400}, db.outbox)
}
