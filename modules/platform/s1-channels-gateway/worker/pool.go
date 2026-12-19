package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

type Pool[T any] struct {
	queue    Queue[T]
	executor Executor[T]
	cfg      Config
	wake     chan struct{}
	log      *slog.Logger
}

func New[T any](queue Queue[T], executor Executor[T], cfg Config, log *slog.Logger) (*Pool[T], error) {
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s pool: %w", cfg.Name, err)
	}
	return &Pool[T]{queue: queue, executor: executor, cfg: cfg, wake: make(chan struct{}, cfg.Workers), log: log}, nil
}

func (p *Pool[T]) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	for range p.cfg.Workers {
		w := &worker[T]{pool: p}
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
