package worker_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	waitFor = 2 * time.Second
	tick    = 5 * time.Millisecond
)

var errBoom = errors.New("boom")

type finished struct {
	outcome worker.Outcome
	delay   time.Duration
	owner   uuid.UUID
}

type fakeStore struct {
	mu       sync.Mutex
	jobs     []worker.Job[string]
	owners   map[int64]uuid.UUID
	leases   []time.Duration
	claims   int
	extends  int
	extend   func(n int) (bool, error)
	finished map[int64]finished
}

func newStore(jobs ...worker.Job[string]) *fakeStore {
	return &fakeStore{jobs: jobs, owners: map[int64]uuid.UUID{}, finished: map[int64]finished{}}
}

func (s *fakeStore) Claim(_ context.Context, owner uuid.UUID, lease time.Duration) (worker.Job[string], bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims++
	s.leases = append(s.leases, lease)
	if len(s.jobs) == 0 {
		return worker.Job[string]{}, false, nil
	}
	j := s.jobs[0]
	s.jobs = s.jobs[1:]
	s.owners[j.ID] = owner
	return j, true, nil
}

func (s *fakeStore) Extend(context.Context, int64, uuid.UUID, time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extends++
	if s.extend == nil {
		return true, nil
	}
	return s.extend(s.extends)
}

func (s *fakeStore) Finish(_ context.Context, id int64, owner uuid.UUID, o worker.Outcome, delay time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished[id] = finished{outcome: o, delay: delay, owner: owner}
	return nil
}

func (s *fakeStore) add(j worker.Job[string]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, j)
}

func (s *fakeStore) result(id int64) (finished, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.finished[id]
	return f, ok
}

func (s *fakeStore) counts() (claims, extends int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.claims, s.extends
}

type execFunc func(ctx context.Context, job worker.Job[string]) error

func (f execFunc) Execute(ctx context.Context, job worker.Job[string]) error { return f(ctx, job) }

func config() worker.Config {
	return worker.Config{
		Name:      "inbox",
		Workers:   1,
		Lease:     200 * time.Millisecond,
		Heartbeat: 50 * time.Millisecond,
		Timeout:   time.Second,
		Idle:      10 * time.Millisecond,
		Backoff:   worker.Backoff{First: time.Second, Max: 4 * time.Second, For: 10 * time.Second},
	}
}

func start(t *testing.T, s *fakeStore, exec execFunc, cfg worker.Config) (*worker.Pool[string], context.CancelFunc) {
	t.Helper()
	p, err := worker.New(s, exec, cfg, testutil.DiscardLog())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		_ = p.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return p, cancel
}

func waitResult(t *testing.T, s *fakeStore, id int64) finished {
	t.Helper()
	var f finished
	require.Eventually(t, func() bool {
		var ok bool
		f, ok = s.result(id)
		return ok
	}, waitFor, tick)
	return f
}

func TestOutcomes(t *testing.T) {
	for name, tc := range map[string]struct {
		attempts int
		err      error
		outcome  worker.Outcome
		delay    time.Duration
	}{
		"success":                {err: nil, outcome: worker.Complete},
		"error retries":          {attempts: 2, err: errBoom, outcome: worker.Retry, delay: 4 * time.Second},
		"backoff capped":         {attempts: 3, err: errBoom, outcome: worker.Retry, delay: 4 * time.Second},
		"backoff exhausted":      {attempts: 4, err: errBoom, outcome: worker.Fail},
		"stop fails":             {err: worker.Stop(errBoom), outcome: worker.Fail},
		"retry after":            {attempts: 100, err: worker.RetryAfter(errBoom, 7*time.Second), outcome: worker.Retry, delay: 7 * time.Second},
		"timeout retries":        {err: context.DeadlineExceeded, outcome: worker.Retry, delay: time.Second},
		"stop wins over backoff": {attempts: 100, err: worker.Stop(errBoom), outcome: worker.Fail},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(worker.Job[string]{ID: 1, Attempts: tc.attempts, Row: "a"})
			start(t, s, func(context.Context, worker.Job[string]) error { return tc.err }, config())

			f := waitResult(t, s, 1)
			require.Equal(t, tc.outcome, f.outcome)
			require.Equal(t, tc.delay, f.delay)
		})
	}
}

func TestFinishUsesClaimOwnerAndLease(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	start(t, s, func(context.Context, worker.Job[string]) error { return nil }, config())

	f := waitResult(t, s, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, s.owners[1], f.owner)
	require.NotEqual(t, uuid.Nil, f.owner)
	require.Equal(t, 200*time.Millisecond, s.leases[0])
}

func TestReleasesOnShutdown(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	started := make(chan struct{})
	_, cancel := start(t, s, func(ctx context.Context, _ worker.Job[string]) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}, config())

	<-started
	cancel()

	require.Equal(t, worker.Release, waitResult(t, s, 1).outcome)
}

func TestLeaseLostCancelsExecution(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	s.extend = func(int) (bool, error) { return false, nil }
	cause := make(chan error, 1)
	start(t, s, func(ctx context.Context, _ worker.Job[string]) error {
		<-ctx.Done()
		cause <- context.Cause(ctx)
		return ctx.Err()
	}, config())

	require.EqualError(t, <-cause, "lease lost")
	require.Eventually(t, func() bool {
		claims, _ := s.counts()
		return claims >= 2
	}, waitFor, tick)
	_, ok := s.result(1)
	require.False(t, ok)
}

func TestExtendErrorWithinLeaseKeepsRunning(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	s.extend = func(n int) (bool, error) {
		if n%2 == 1 {
			return false, errBoom
		}
		return true, nil
	}
	start(t, s, func(ctx context.Context, _ worker.Job[string]) error {
		for {
			if _, extends := s.counts(); extends >= 6 {
				return ctx.Err()
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(tick):
			}
		}
	}, config())

	require.Equal(t, worker.Complete, waitResult(t, s, 1).outcome)
}

func TestExtendErrorPastLeaseLosesJob(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	s.extend = func(int) (bool, error) { return false, errBoom }
	cause := make(chan error, 1)
	var lost time.Duration
	start(t, s, func(ctx context.Context, _ worker.Job[string]) error {
		began := time.Now()
		<-ctx.Done()
		lost = time.Since(began)
		cause <- context.Cause(ctx)
		return ctx.Err()
	}, config())

	require.EqualError(t, <-cause, "lease lost")
	require.Less(t, lost, config().Lease)
	_, extends := s.counts()
	require.GreaterOrEqual(t, extends, 3)
	require.Eventually(t, func() bool {
		claims, _ := s.counts()
		return claims >= 2
	}, waitFor, tick)
	_, ok := s.result(1)
	require.False(t, ok)
}

func TestWakeClaimsAtOnce(t *testing.T) {
	s := newStore()
	cfg := config()
	cfg.Idle = time.Minute
	p, _ := start(t, s, func(context.Context, worker.Job[string]) error { return nil }, cfg)
	require.Eventually(t, func() bool {
		claims, _ := s.counts()
		return claims >= 1
	}, waitFor, tick)

	s.add(worker.Job[string]{ID: 1})
	p.Wake()

	require.Equal(t, worker.Complete, waitResult(t, s, 1).outcome)
}

func TestNewValidatesConfig(t *testing.T) {
	for name, change := range map[string]func(*worker.Config){
		"no workers":       func(c *worker.Config) { c.Workers = 0 },
		"heartbeat rare":   func(c *worker.Config) { c.Heartbeat = c.Lease / 2 },
		"no heartbeat":     func(c *worker.Config) { c.Heartbeat = 0 },
		"no timeout":       func(c *worker.Config) { c.Timeout = 0 },
		"no idle":          func(c *worker.Config) { c.Idle = 0 },
		"no backoff":       func(c *worker.Config) { c.Backoff.First = 0 },
		"backoff over max": func(c *worker.Config) { c.Backoff.Max = c.Backoff.First / 2 },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config()
			change(&cfg)
			_, err := worker.New(newStore(), execFunc(nil), cfg, testutil.DiscardLog())
			require.Error(t, err)
		})
	}
}

func TestBackoffNext(t *testing.T) {
	b := worker.Backoff{First: 5 * time.Second, Max: 5 * time.Minute, For: time.Hour}
	for _, tc := range []struct {
		attempts int
		delay    time.Duration
		retry    bool
	}{
		{attempts: 0, delay: 5 * time.Second, retry: true},
		{attempts: 1, delay: 10 * time.Second, retry: true},
		{attempts: 5, delay: 160 * time.Second, retry: true},
		{attempts: 6, delay: 5 * time.Minute, retry: true},
		{attempts: 16, delay: 5 * time.Minute, retry: true},
		{attempts: 17, delay: 5 * time.Minute, retry: false},
	} {
		delay, retry := b.Next(tc.attempts)
		require.Equal(t, tc.delay, delay, tc.attempts)
		require.Equal(t, tc.retry, retry, tc.attempts)
	}
}
