package worker

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"system1/platform/internal/apperr"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/messenger"
)

const (
	lease         = 12 * time.Minute
	handleTimeout = 11 * time.Minute
	idleCheck     = 5 * time.Second
)

type Job[T any] struct {
	ID       int64
	Attempts int
	Row      T
}

type Queue[T any] interface {
	Claim(ctx context.Context, lease time.Duration) (Job[T], bool, error)
	NextTryAt(ctx context.Context) (time.Time, bool, error)
	Complete(ctx context.Context, id int64) error
	Retry(ctx context.Context, id int64, delay time.Duration) error
	Fail(ctx context.Context, id int64) error
	Release(ctx context.Context, id int64) error
	Delay(job Job[T], err error) (time.Duration, bool)
}

type Handle[T any] func(ctx context.Context, row T) error

type Group[T any] struct {
	name    string
	queue   Queue[T]
	handle  Handle[T]
	workers int
	wake    chan struct{}
	log     *slog.Logger
}

func New[T any](name string, queue Queue[T], handle Handle[T], workers int, log *slog.Logger) *Group[T] {
	return &Group[T]{name: name, queue: queue, handle: handle, workers: workers, wake: make(chan struct{}, workers), log: log}
}

func (g *Group[T]) Wake() {
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

func (g *Group[T]) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for range g.workers {
		wg.Go(func() { g.work(ctx) })
	}
	wg.Wait()
	return nil
}

func (g *Group[T]) work(ctx context.Context) {
	for ctx.Err() == nil {
		if !g.next(ctx) {
			g.sleep(ctx)
		}
	}
}

func (g *Group[T]) next(ctx context.Context) bool {
	job, ok, err := g.queue.Claim(ctx, lease)
	if err != nil {
		g.warn(ctx, "claim failed", err)
		return false
	}
	if !ok {
		return false
	}
	g.process(ctx, job)
	return true
}

func (g *Group[T]) sleep(ctx context.Context) {
	wait := idleCheck
	at, ok, err := g.queue.NextTryAt(ctx)
	switch {
	case err != nil:
		g.warn(ctx, "next try at failed", err)
	case ok:
		wait = min(wait, time.Until(at))
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-g.wake:
	case <-t.C:
	}
}

func (g *Group[T]) process(ctx context.Context, job Job[T]) {
	ctx = logx.With(ctx, slog.Int64(g.name+".id", job.ID))
	handleCtx, cancel := context.WithTimeout(ctx, handleTimeout)
	err := g.handle(handleCtx, job.Row)
	cancel()
	stopping := ctx.Err() != nil
	if err := g.finish(context.WithoutCancel(ctx), job, err, stopping); err != nil {
		g.log.WarnContext(ctx, "finish failed", slog.String("exception.message", err.Error()))
	}
}

func (g *Group[T]) finish(ctx context.Context, job Job[T], err error, stopping bool) error {
	switch {
	case err == nil:
		return g.queue.Complete(ctx, job.ID)
	case stopping:
		return g.queue.Release(ctx, job.ID)
	case Permanent(err):
		g.log.ErrorContext(ctx, "handle failed", slog.String("exception.message", err.Error()))
		return g.queue.Fail(ctx, job.ID)
	}
	delay, ok := g.queue.Delay(job, err)
	if !ok {
		g.log.ErrorContext(ctx, "handle failed after retries", slog.Int("attempts", job.Attempts+1), slog.String("exception.message", err.Error()))
		return g.queue.Fail(ctx, job.ID)
	}
	g.log.WarnContext(ctx, "handle failed, will retry", slog.Int("attempts", job.Attempts+1), slog.String("exception.message", err.Error()))
	return g.queue.Retry(ctx, job.ID, delay)
}

func (g *Group[T]) warn(ctx context.Context, msg string, err error) {
	if ctx.Err() == nil {
		g.log.WarnContext(ctx, msg, slog.String("exception.message", err.Error()))
	}
}

func Permanent(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var me *messenger.Error
	if errors.As(err, &me) {
		return permanentStatus(me.Status)
	}
	_, ok := apperr.As(err)
	return ok
}

func permanentStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	case http.StatusNotImplemented:
		return true
	}
	return status >= http.StatusBadRequest && status < http.StatusInternalServerError
}

func Backoff(attempts int, first, limit time.Duration) (next, waited time.Duration) {
	next = first
	for range attempts {
		waited += next
		next = min(2*next, limit)
	}
	return next, waited
}
