package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/logx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	waitFor = 2 * time.Second
	tick    = 5 * time.Millisecond
)

var errBoom = errors.New("boom")

const (
	completed = "complete"
	retried   = "retry"
	failed    = "fail"
	released  = "release"
)

type finished struct {
	outcome string
	delay   time.Duration
}

type fakeStore struct {
	mu       sync.Mutex
	jobs     []worker.Job[string]
	claims   int
	extends  int
	extend   func(n int) (bool, error)
	finished map[int64]finished
}

func newStore(jobs ...worker.Job[string]) *fakeStore {
	return &fakeStore{jobs: jobs, finished: map[int64]finished{}}
}

func (s *fakeStore) Claim(context.Context) (worker.Job[string], bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims++
	if len(s.jobs) == 0 {
		return worker.Job[string]{}, false, nil
	}
	j := s.jobs[0]
	s.jobs = s.jobs[1:]
	return j, true, nil
}

func (s *fakeStore) Heartbeat(context.Context, worker.Job[string]) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extends++
	if s.extend == nil {
		return true, nil
	}
	return s.extend(s.extends)
}

func (s *fakeStore) finish(job worker.Job[string], outcome string, delay time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finished[job.ID] = finished{outcome: outcome, delay: delay}
	return nil
}

func (s *fakeStore) Complete(_ context.Context, job worker.Job[string]) error {
	return s.finish(job, completed, 0)
}

func (s *fakeStore) Retry(_ context.Context, job worker.Job[string], delay time.Duration) error {
	return s.finish(job, retried, delay)
}

func (s *fakeStore) Fail(_ context.Context, job worker.Job[string]) error {
	return s.finish(job, failed, 0)
}

func (s *fakeStore) Release(_ context.Context, job worker.Job[string]) error {
	return s.finish(job, released, 0)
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

type execFunc func(ctx context.Context, job worker.Job[string]) (worker.Result, error)

func (f execFunc) Execute(ctx context.Context, job worker.Job[string]) (worker.Result, error) {
	return f(ctx, job)
}

func config() worker.Config {
	return worker.Config{
		Name:      "inbox",
		Workers:   1,
		Lease:     200 * time.Millisecond,
		Heartbeat: 50 * time.Millisecond,
		Timeout:   time.Second,
		Idle:      10 * time.Millisecond,
	}
}

func start(t *testing.T, s *fakeStore, exec execFunc, cfg worker.Config) (*worker.Pool[string], context.CancelFunc) {
	t.Helper()
	return startLogged(t, s, exec, cfg, testutil.DiscardLog())
}

func startLogged(t *testing.T, s *fakeStore, exec execFunc, cfg worker.Config, log *slog.Logger) (*worker.Pool[string], context.CancelFunc) {
	t.Helper()
	p, err := worker.New(s, exec, cfg, log)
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
		result  worker.Result
		err     error
		outcome string
		delay   time.Duration
		level   string
	}{
		"done":   {result: worker.Done(), outcome: completed, level: "DEBUG"},
		"retry":  {result: worker.RetryIn(7 * time.Second), err: errBoom, outcome: retried, delay: 7 * time.Second, level: "WARN"},
		"failed": {result: worker.Failed(), err: errBoom, outcome: failed, level: "ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(worker.Job[string]{ID: 1, Attempts: 2, Row: "a"})
			var logs logBuffer
			startLogged(t, s, func(context.Context, worker.Job[string]) (worker.Result, error) { return tc.result, tc.err }, config(), logs.logger())

			f := waitResult(t, s, 1)
			require.Equal(t, tc.outcome, f.outcome)
			require.Equal(t, tc.delay, f.delay)
			lines := logs.lines(t)
			require.Len(t, lines, 1)
			require.Equal(t, tc.level, lines[0]["level"])
			require.EqualValues(t, 1, lines[0]["inbox.id"])
			require.EqualValues(t, 3, lines[0]["inbox.attempt"])
			if tc.err != nil {
				require.Equal(t, tc.err.Error(), lines[0]["exception.message"])
			}
		})
	}
}

func TestReleasesOnShutdown(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	started := make(chan struct{})
	_, cancel := start(t, s, func(ctx context.Context, _ worker.Job[string]) (worker.Result, error) {
		close(started)
		<-ctx.Done()
		return worker.Failed(), ctx.Err()
	}, config())

	<-started
	cancel()

	require.Equal(t, released, waitResult(t, s, 1).outcome)
}

func TestLeaseLostCancelsExecution(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	s.extend = func(int) (bool, error) { return false, nil }
	cause := make(chan error, 1)
	start(t, s, func(ctx context.Context, _ worker.Job[string]) (worker.Result, error) {
		<-ctx.Done()
		cause <- context.Cause(ctx)
		return worker.Failed(), ctx.Err()
	}, config())

	require.EqualError(t, <-cause, "lease lost")
	require.Eventually(t, func() bool {
		claims, _ := s.counts()
		return claims >= 2
	}, waitFor, tick)
	_, ok := s.result(1)
	require.False(t, ok)
}

func TestExecutorLeaseLostSkipsFinish(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	var logs logBuffer
	startLogged(t, s, func(context.Context, worker.Job[string]) (worker.Result, error) {
		return worker.Failed(), fmt.Errorf("mark sent: %w", worker.ErrLeaseLost)
	}, config(), logs.logger())

	require.Eventually(t, func() bool { return len(logs.lines(t)) == 1 }, waitFor, tick)
	line := logs.lines(t)[0]
	require.Equal(t, "WARN", line["level"])
	require.Equal(t, "job lease lost", line["msg"])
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
	start(t, s, func(ctx context.Context, _ worker.Job[string]) (worker.Result, error) {
		for {
			if _, extends := s.counts(); extends >= 6 {
				return worker.Done(), ctx.Err()
			}
			select {
			case <-ctx.Done():
				return worker.Failed(), ctx.Err()
			case <-time.After(tick):
			}
		}
	}, config())

	require.Equal(t, completed, waitResult(t, s, 1).outcome)
}

func TestExtendErrorPastLeaseLosesJob(t *testing.T) {
	s := newStore(worker.Job[string]{ID: 1})
	s.extend = func(int) (bool, error) { return false, errBoom }
	cause := make(chan error, 1)
	var lost time.Duration
	start(t, s, func(ctx context.Context, _ worker.Job[string]) (worker.Result, error) {
		began := time.Now()
		<-ctx.Done()
		lost = time.Since(began)
		cause <- context.Cause(ctx)
		return worker.Failed(), ctx.Err()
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
	p, _ := start(t, s, func(context.Context, worker.Job[string]) (worker.Result, error) { return worker.Done(), nil }, cfg)
	require.Eventually(t, func() bool {
		claims, _ := s.counts()
		return claims >= 1
	}, waitFor, tick)

	s.add(worker.Job[string]{ID: 1})
	p.Wake()

	require.Equal(t, completed, waitResult(t, s, 1).outcome)
}

func TestNewValidatesConfig(t *testing.T) {
	for name, change := range map[string]func(*worker.Config){
		"no workers":     func(c *worker.Config) { c.Workers = 0 },
		"heartbeat rare": func(c *worker.Config) { c.Heartbeat = c.Lease / 2 },
		"no heartbeat":   func(c *worker.Config) { c.Heartbeat = 0 },
		"no timeout":     func(c *worker.Config) { c.Timeout = 0 },
		"no idle":        func(c *worker.Config) { c.Idle = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := config()
			change(&cfg)
			_, err := worker.New(newStore(), execFunc(nil), cfg, testutil.DiscardLog())
			require.Error(t, err)
		})
	}
}

func TestBackoff(t *testing.T) {
	for attempts, delay := range []time.Duration{
		1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second,
		32 * time.Second, time.Minute, time.Minute,
	} {
		require.Equal(t, delay, worker.Backoff(attempts, time.Second, time.Minute), attempts)
	}
	require.Equal(t, time.Minute, worker.Backoff(1000, time.Second, time.Minute))
}

type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) logger() *slog.Logger {
	return slog.New(logx.NewHandler(slog.NewJSONHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

func (b *logBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var lines []map[string]any
	for line := range bytes.Lines(b.buf.Bytes()) {
		var m map[string]any
		require.NoError(t, json.Unmarshal(line, &m))
		lines = append(lines, m)
	}
	return lines
}
