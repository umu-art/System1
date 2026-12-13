package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type Backoff struct {
	First time.Duration
	Max   time.Duration
	For   time.Duration
}

func (b Backoff) Next(attempts int) (time.Duration, bool) {
	next, waited := b.First, time.Duration(0)
	for range attempts {
		waited += next
		next = min(2*next, b.Max)
	}
	return next, waited < b.For
}

type StopError struct {
	Err error
}

func Stop(err error) error { return &StopError{Err: err} }

func (e *StopError) Error() string { return e.Err.Error() }

func (e *StopError) Unwrap() error { return e.Err }

type RetryAfterError struct {
	Err   error
	Delay time.Duration
}

func RetryAfter(err error, d time.Duration) error { return &RetryAfterError{Err: err, Delay: d} }

func (e *RetryAfterError) Error() string { return e.Err.Error() }

func (e *RetryAfterError) Unwrap() error { return e.Err }

func (p *Pool[T]) decide(ctx context.Context, attempts int, err error) (Outcome, time.Duration) {
	var stop *StopError
	var after *RetryAfterError
	switch {
	case err == nil:
		return Complete, 0
	case ctx.Err() != nil:
		return Release, 0
	case errors.As(err, &stop):
		p.log.ErrorContext(ctx, "handle failed", slog.String("exception.message", err.Error()))
		return Fail, 0
	case errors.As(err, &after):
		p.retrying(ctx, attempts, err)
		return Retry, after.Delay
	}
	delay, ok := p.cfg.Backoff.Next(attempts)
	if !ok {
		p.log.ErrorContext(ctx, "handle failed after retries", slog.Int("attempts", attempts+1), slog.String("exception.message", err.Error()))
		return Fail, 0
	}
	p.retrying(ctx, attempts, err)
	return Retry, delay
}

func (p *Pool[T]) retrying(ctx context.Context, attempts int, err error) {
	p.log.WarnContext(ctx, "handle failed, will retry", slog.Int("attempts", attempts+1), slog.String("exception.message", err.Error()))
}
