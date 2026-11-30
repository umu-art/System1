package logx

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
)

// New создаёт JSON-логгер в stdout, каждая запись помечена сервисом и окружением и дополнена полями из ctx.
func New(level, service, env string) (*slog.Logger, error) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("parse log level %q: %w", level, err)
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l})
	return slog.New(NewHandler(h)).With(
		slog.String("service.name", service),
		slog.String("deployment.environment.name", env),
	), nil
}

type ctxKey struct{}

// With возвращает ctx, записи с которым логгер дополнит полями attrs.
func With(ctx context.Context, attrs ...slog.Attr) context.Context {
	prev, _ := ctx.Value(ctxKey{}).([]slog.Attr)
	all := make([]slog.Attr, 0, len(prev)+len(attrs))
	all = append(all, prev...)
	all = append(all, attrs...)
	return context.WithValue(ctx, ctxKey{}, all)
}

// Handler дописывает в запись поля из ctx, которых в ней ещё нет.
type Handler struct {
	slog.Handler
	keys map[string]struct{}
}

func NewHandler(h slog.Handler) *Handler {
	return &Handler{Handler: h}
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	attrs, _ := ctx.Value(ctxKey{}).([]slog.Attr)
	if len(attrs) == 0 {
		return h.Handler.Handle(ctx, r)
	}
	seen := make(map[string]struct{}, len(h.keys)+r.NumAttrs())
	for k := range h.keys {
		seen[k] = struct{}{}
	}
	r.Attrs(func(a slog.Attr) bool {
		seen[a.Key] = struct{}{}
		return true
	})
	// Поздние поля ctx перекрывают ранние с тем же ключом, в запись поля идут в порядке добавления в ctx.
	picked := make([]slog.Attr, 0, len(attrs))
	for i := len(attrs) - 1; i >= 0; i-- {
		if _, ok := seen[attrs[i].Key]; ok {
			continue
		}
		seen[attrs[i].Key] = struct{}{}
		picked = append(picked, attrs[i])
	}
	slices.Reverse(picked)
	r.AddAttrs(picked...)
	return h.Handler.Handle(ctx, r)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	keys := make(map[string]struct{}, len(h.keys)+len(attrs))
	for k := range h.keys {
		keys[k] = struct{}{}
	}
	for _, a := range attrs {
		keys[a.Key] = struct{}{}
	}
	return &Handler{Handler: h.Handler.WithAttrs(attrs), keys: keys}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{Handler: h.Handler.WithGroup(name), keys: h.keys}
}
