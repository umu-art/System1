package worker

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Job[T any] struct {
	ID       int64
	Attempts int
	Owner    uuid.UUID
	Row      T
}

type Queue[T any] interface {
	Claim(ctx context.Context) (Job[T], bool, error)
	Heartbeat(ctx context.Context, job Job[T]) (bool, error)
	Complete(ctx context.Context, job Job[T]) error
	Retry(ctx context.Context, job Job[T], delay time.Duration) error
	Fail(ctx context.Context, job Job[T]) error
	Release(ctx context.Context, job Job[T]) error
}

type Executor[T any] interface {
	Execute(ctx context.Context, job Job[T]) (Result, error)
}
