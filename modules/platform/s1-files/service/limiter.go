package service

import (
	"context"
	"fmt"
	"time"

	"system1/platform/internal/apperr"
)

// Limiter ограничивает число файлов, которые одновременно загружаются в S3.
type Limiter struct {
	slots        chan struct{}
	queueTimeout time.Duration
}

func NewLimiter(maxUploads int, queueTimeout time.Duration) *Limiter {
	return &Limiter{slots: make(chan struct{}, maxUploads), queueTimeout: queueTimeout}
}

// Acquire ждёт свободное место не дольше queueTimeout, release освобождает место.
func (l *Limiter) Acquire(ctx context.Context) (func(), error) {
	wait := time.NewTimer(l.queueTimeout)
	defer wait.Stop()
	select {
	case l.slots <- struct{}{}:
		return func() { <-l.slots }, nil
	case <-wait.C:
		return nil, apperr.Unavailable("too many uploads")
	case <-ctx.Done():
		return nil, fmt.Errorf("wait upload slot: %w", ctx.Err())
	}
}
