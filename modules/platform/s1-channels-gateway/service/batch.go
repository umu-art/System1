package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/telegram"
)

// maxHandleAttempts — сколько раз шлюз пробует обработать событие, прежде чем пропустить его.
const maxHandleAttempts = 5

// handleBatch обрабатывает пачку событий канала: события одного чата по порядку, разные чаты параллельно, не больше p.workers сразу.
// Возвращает false, если ctx отменили раньше, чем пачка обработана.
func (p *Pollers) handleBatch(ctx context.Context, log *slog.Logger, id uuid.UUID, token string, updates []telegram.Update) bool {
	var g errgroup.Group
	g.SetLimit(p.workers)
	for _, chat := range byChat(updates) {
		g.Go(func() error {
			for _, u := range chat {
				if !p.handleWithRetry(ctx, log, id, token, u) {
					return nil
				}
			}
			return nil
		})
	}
	_ = g.Wait()
	return ctx.Err() == nil
}

// byChat делит события по чатам и сохраняет их порядок внутри чата, события без сообщения попадают в одну общую группу.
func byChat(updates []telegram.Update) [][]telegram.Update {
	index := map[int64]int{}
	var groups [][]telegram.Update
	for _, u := range updates {
		var chatID int64
		if u.Message != nil {
			chatID = u.Message.Chat.ID
		}
		i, ok := index[chatID]
		if !ok {
			i = len(groups)
			index[chatID] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], u)
	}
	return groups
}

// handleWithRetry обрабатывает событие и после ошибки повторяет попытку, всего не больше maxHandleAttempts раз.
// Ошибку apperr повтор не исправит, такое событие пропускается сразу. Возвращает false, если ctx отменили раньше.
func (p *Pollers) handleWithRetry(ctx context.Context, log *slog.Logger, id uuid.UUID, token string, u telegram.Update) bool {
	requestID := uuid.NewString()
	ctx = logx.With(httpx.WithRequestID(ctx, requestID), slog.Int64("telegram.update_id", u.UpdateID))
	log = log.With(slog.Int64("telegram.update_id", u.UpdateID), slog.String("http.request.header.x-request-id", requestID))
	for attempt := 1; ; attempt++ {
		err := p.handle(ctx, id, token, u)
		if err == nil {
			return true
		}
		if _, ok := apperr.As(err); ok {
			log.Warn("update skipped", slog.String("exception.message", err.Error()))
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if attempt == maxHandleAttempts {
			log.Warn("update skipped after retries", slog.Int("attempts", attempt), slog.String("exception.message", err.Error()))
			return true
		}
		log.Warn("handle update failed", slog.String("exception.message", err.Error()))
		if !sleep(ctx, p.retry) {
			return false
		}
	}
}
