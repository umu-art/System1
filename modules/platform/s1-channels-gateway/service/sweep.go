package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"system1/platform/internal/apperr"
)

const (
	sweepEvery   = 3 * time.Hour
	sweepTimeout = 10 * time.Minute
)

func (s *Channel) Sweep(ctx context.Context, log *slog.Logger) error {
	t := time.NewTicker(sweepEvery)
	defer t.Stop()
	for {
		s.sweep(ctx, log)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (s *Channel) sweep(ctx context.Context, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, sweepTimeout)
	defer cancel()
	ids, err := s.q.ListRemovedServiceChannelIDs(ctx)
	if err != nil {
		if !errors.Is(ctx.Err(), context.Canceled) {
			log.WarnContext(ctx, "list removed service channels failed", slog.String("exception.message", err.Error()))
		}
		return
	}
	for _, id := range ids {
		err := s.sweepChannel(ctx, id)
		if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
			continue
		}
		if err == nil {
			continue
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		log.WarnContext(ctx, "sweep channel failed", slog.String("channel.id", id.String()), slog.String("exception.message", err.Error()))
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *Channel) sweepChannel(ctx context.Context, id uuid.UUID) error {
	ch, err := s.q.GetSweepChannelBot(ctx, id)
	if err != nil {
		return channelErr(err)
	}
	return s.remove(ctx, id, ch.Platform, ch.Token)
}
