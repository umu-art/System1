package service

import (
	"context"
	"fmt"
	"time"

	"system1/platform/internal/apperr"
)

// Limiter ограничивает число файлов, которые одновременно загружаются в S3.
type Limiter struct {
	slots         chan struct{}
	queueTimeout  time.Duration
	streamTimeout time.Duration
}

func NewLimiter(maxUploads int, queueTimeout, streamTimeout time.Duration) *Limiter {
	return &Limiter{slots: make(chan struct{}, maxUploads), queueTimeout: queueTimeout, streamTimeout: streamTimeout}
}

// Acquire ждёт свободное место не дольше queueTimeout и возвращает контекст с таймаутом передачи файла, release освобождает место.
func (l *Limiter) Acquire(ctx context.Context) (context.Context, func(), error) {
	wait := time.NewTimer(l.queueTimeout)
	defer wait.Stop()
	select {
	case l.slots <- struct{}{}:
	case <-wait.C:
		return nil, nil, apperr.Unavailable("too many uploads")
	case <-ctx.Done():
		return nil, nil, fmt.Errorf("wait upload slot: %w", ctx.Err())
	}
	streamCtx, cancel := context.WithTimeout(ctx, l.streamTimeout)
	release := func() {
		cancel()
		<-l.slots
	}
	return streamCtx, release, nil
}
