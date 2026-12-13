package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Job[T any] struct {
	ID       int64
	Attempts int
	Owner    uuid.UUID
	Row      T
}

type Outcome int

const (
	Complete Outcome = iota
	Retry
	Fail
	Release
)

type Store[T any] interface {
	Claim(ctx context.Context, owner uuid.UUID, lease time.Duration) (Job[T], bool, error)
	Extend(ctx context.Context, id int64, owner uuid.UUID, lease time.Duration) (bool, error)
	Finish(ctx context.Context, id int64, owner uuid.UUID, o Outcome, delay time.Duration) error
}

type Executor[T any] interface {
	Execute(ctx context.Context, job Job[T]) error
}

type Config struct {
	Name      string
	Workers   int
	Lease     time.Duration
	Heartbeat time.Duration
	Timeout   time.Duration
	Idle      time.Duration
	Backoff   Backoff
}

type Pool[T any] struct {
	store    Store[T]
	executor Executor[T]
	cfg      Config
	wake     chan struct{}
	log      *slog.Logger
}

func New[T any](store Store[T], executor Executor[T], cfg Config, log *slog.Logger) (*Pool[T], error) {
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s pool: %w", cfg.Name, err)
	}
	return &Pool[T]{store: store, executor: executor, cfg: cfg, wake: make(chan struct{}, cfg.Workers), log: log}, nil
}

func (c Config) validate() error {
	switch {
	case c.Workers <= 0:
		return errors.New("workers must be positive")
	case c.Heartbeat <= 0 || c.Heartbeat >= c.Lease/2:
		return errors.New("heartbeat must be positive and less than half of lease")
	case c.Timeout <= 0 || c.Idle <= 0:
		return errors.New("timeout and idle must be positive")
	case c.Backoff.First <= 0 || c.Backoff.Max < c.Backoff.First:
		return errors.New("backoff first must be positive and not above max")
	}
	return nil
}

func (p *Pool[T]) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for range p.cfg.Workers {
		w := &worker[T]{pool: p, owner: uuid.New()}
		wg.Go(func() { w.run(ctx) })
	}
	wg.Wait()
	return nil
}

func (p *Pool[T]) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Pool[T]) warn(ctx context.Context, msg string, err error) {
	if ctx.Err() == nil {
		p.log.WarnContext(ctx, msg, slog.String("exception.message", err.Error()))
	}
}
