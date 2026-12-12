package worker_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	waitFor = 2 * time.Second
	tick    = 5 * time.Millisecond
)

type pending struct {
	job     worker.Job[string]
	readyAt time.Time
}

type fakeQueue struct {
	mu       sync.Mutex
	pending  []pending
	outcomes map[int64]string
	delays   map[int64]time.Duration
	leases   []time.Duration
	delay    func(worker.Job[string]) (time.Duration, bool)
}

func newQueue(jobs ...worker.Job[string]) *fakeQueue {
	q := &fakeQueue{
		outcomes: map[int64]string{},
		delays:   map[int64]time.Duration{},
		delay:    func(worker.Job[string]) (time.Duration, bool) { return time.Minute, true },
	}
	for _, j := range jobs {
		q.add(j, time.Time{})
	}
	return q
}

func (q *fakeQueue) add(j worker.Job[string], readyAt time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pending = append(q.pending, pending{job: j, readyAt: readyAt})
}

func (q *fakeQueue) Claim(_ context.Context, lease time.Duration) (worker.Job[string], bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.leases = append(q.leases, lease)
	for i, p := range q.pending {
		if !p.readyAt.After(time.Now()) {
			q.pending = append(q.pending[:i], q.pending[i+1:]...)
			return p.job, true, nil
		}
	}
	return worker.Job[string]{}, false, nil
}

func (q *fakeQueue) NextTryAt(context.Context) (time.Time, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		return time.Time{}, false, nil
	}
	at := q.pending[0].readyAt
	for _, p := range q.pending {
		if p.readyAt.Before(at) {
			at = p.readyAt
		}
	}
	return at, true, nil
}

func (q *fakeQueue) set(id int64, outcome string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.outcomes[id] = outcome
	return nil
}

func (q *fakeQueue) Complete(_ context.Context, id int64) error { return q.set(id, "complete") }
func (q *fakeQueue) Fail(_ context.Context, id int64) error     { return q.set(id, "fail") }
func (q *fakeQueue) Release(_ context.Context, id int64) error  { return q.set(id, "release") }

func (q *fakeQueue) Retry(_ context.Context, id int64, delay time.Duration) error {
	q.mu.Lock()
	q.delays[id] = delay
	q.mu.Unlock()
	return q.set(id, "retry")
}

func (q *fakeQueue) Delay(j worker.Job[string], _ error) (time.Duration, bool) {
	return q.delay(j)
}

func (q *fakeQueue) outcome(id int64) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.outcomes[id]
}

func start(t *testing.T, q *fakeQueue, handle worker.Handle[string], workers int) (*worker.Group[string], context.CancelFunc, <-chan struct{}) {
	t.Helper()
	g := worker.New("inbox", q, handle, workers, testutil.DiscardLog())
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		_ = g.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return g, cancel, done
}

func waitOutcome(t *testing.T, q *fakeQueue, id int64, want string) {
	t.Helper()
	require.Eventually(t, func() bool { return q.outcome(id) == want }, waitFor, tick)
}

func TestOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{name: "success", want: "complete"},
		{name: "apperr", err: fmt.Errorf("create message: %w", apperr.Invalid("bad")), want: "fail"},
		{name: "messenger 403", err: &messenger.Error{Status: http.StatusForbidden}, want: "fail"},
		{name: "messenger 501", err: &messenger.Error{Status: http.StatusNotImplemented}, want: "fail"},
		{name: "messenger 408", err: &messenger.Error{Status: http.StatusRequestTimeout}, want: "retry"},
		{name: "messenger 429", err: &messenger.Error{Status: http.StatusTooManyRequests}, want: "retry"},
		{name: "messenger 502", err: &messenger.Error{Status: http.StatusBadGateway}, want: "retry"},
		{name: "network or database", err: errors.New("connection refused"), want: "retry"},
		{name: "timeout", err: fmt.Errorf("download: %w", context.DeadlineExceeded), want: "retry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := newQueue(worker.Job[string]{ID: 1, Row: "a"})

			start(t, q, func(context.Context, string) error { return tc.err }, 1)

			waitOutcome(t, q, 1, tc.want)
		})
	}
}

func TestRetryUsesQueueDelay(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1, Attempts: 3})
	var got worker.Job[string]
	q.delay = func(j worker.Job[string]) (time.Duration, bool) {
		got = j
		return 7 * time.Second, true
	}

	start(t, q, func(context.Context, string) error { return errors.New("down") }, 1)

	waitOutcome(t, q, 1, "retry")
	q.mu.Lock()
	defer q.mu.Unlock()
	require.Equal(t, 7*time.Second, q.delays[1])
	require.Equal(t, 3, got.Attempts)
}

func TestFailsWhenQueueStopsRetrying(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1})
	q.delay = func(worker.Job[string]) (time.Duration, bool) { return 0, false }

	start(t, q, func(context.Context, string) error { return errors.New("down") }, 1)

	waitOutcome(t, q, 1, "fail")
}

func TestReleasesOnShutdown(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1})
	started := make(chan struct{})
	_, cancel, done := start(t, q, func(ctx context.Context, _ string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}, 1)
	<-started

	cancel()

	<-done
	require.Equal(t, "release", q.outcome(1))
}

func TestLeaseAndHandleTimeout(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1})
	var deadline time.Time
	start(t, q, func(ctx context.Context, _ string) error {
		deadline, _ = ctx.Deadline()
		return nil
	}, 1)

	waitOutcome(t, q, 1, "complete")
	require.WithinDuration(t, time.Now().Add(11*time.Minute), deadline, time.Second)
	q.mu.Lock()
	defer q.mu.Unlock()
	require.Equal(t, 12*time.Minute, q.leases[0])
}

func TestHandlesRowsInParallel(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1}, worker.Job[string]{ID: 2}, worker.Job[string]{ID: 3})
	var wg sync.WaitGroup
	wg.Add(3)
	start(t, q, func(context.Context, string) error {
		wg.Done()
		wg.Wait()
		return nil
	}, 3)

	for id := int64(1); id <= 3; id++ {
		waitOutcome(t, q, id, "complete")
	}
}

func TestHandlesRowsOneAfterAnother(t *testing.T) {
	q := newQueue(worker.Job[string]{ID: 1}, worker.Job[string]{ID: 2})

	start(t, q, func(context.Context, string) error { return nil }, 1)

	waitOutcome(t, q, 1, "complete")
	waitOutcome(t, q, 2, "complete")
}

func TestWakeStartsWork(t *testing.T) {
	q := newQueue()
	g, _, _ := start(t, q, func(context.Context, string) error { return nil }, 1)
	time.Sleep(50 * time.Millisecond)

	q.add(worker.Job[string]{ID: 1}, time.Time{})
	g.Wake()

	waitOutcome(t, q, 1, "complete")
}

func TestWakesAtNextTryAt(t *testing.T) {
	q := newQueue()
	q.add(worker.Job[string]{ID: 1}, time.Now().Add(200*time.Millisecond))

	start(t, q, func(context.Context, string) error { return nil }, 1)

	waitOutcome(t, q, 1, "complete")
}

func TestBackoff(t *testing.T) {
	for _, tc := range []struct {
		attempts int
		next     time.Duration
		waited   time.Duration
	}{
		{attempts: 0, next: time.Second, waited: 0},
		{attempts: 1, next: 2 * time.Second, waited: time.Second},
		{attempts: 3, next: 8 * time.Second, waited: 7 * time.Second},
		{attempts: 5, next: 10 * time.Second, waited: 25 * time.Second},
	} {
		next, waited := worker.Backoff(tc.attempts, time.Second, 10*time.Second)
		require.Equal(t, tc.next, next, tc.attempts)
		require.Equal(t, tc.waited, waited, tc.attempts)
	}
}
