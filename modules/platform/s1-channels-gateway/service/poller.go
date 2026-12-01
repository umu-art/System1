package service

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/logx"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

// PollInterval — как часто ведущий экземпляр сверяет запущенные опросы с базой.
const PollInterval = 5 * time.Second

// PollRetry — сколько ждать перед повтором после ошибки Telegram, базы или обработки события.
const PollRetry = 5 * time.Second

// pollersLockKey — ключ advisory lock, по которому экземпляры шлюза выбирают ведущего.
const pollersLockKey int64 = 0x53314757

// Connect открывает отдельное соединение с базой и возвращает функцию, которая его закрывает.
type Connect func(ctx context.Context) (sqlc.Querier, func(), error)

// HandleUpdate обрабатывает одно событие канала.
type HandleUpdate func(ctx context.Context, channelID uuid.UUID, update telegram.Update) error

// RemoveChannel удаляет канал вместе с его диалогами, повторный вызов безопасен.
type RemoveChannel func(ctx context.Context, id uuid.UUID) error

// Pollers, пока этот экземпляр держит блокировку ведущего, опрашивает Telegram по всем активным каналам и отправляет через них ответы.
// Каналы удалённых сервисов Pollers удаляет.
type Pollers struct {
	q        sqlc.Querier
	tg       Telegram
	box      *secret.Box
	handle   HandleUpdate
	out      *Outbound
	owners   Owners
	remove   RemoveChannel
	connect  Connect
	log      *slog.Logger
	interval time.Duration
	retry    time.Duration
}

func NewPollers(q sqlc.Querier, tg Telegram, box *secret.Box, handle HandleUpdate, out *Outbound, owners Owners, remove RemoveChannel, connect Connect, log *slog.Logger, interval, retry time.Duration) *Pollers {
	return &Pollers{q: q, tg: tg, box: box, handle: handle, out: out, owners: owners, remove: remove, connect: connect, log: log, interval: interval, retry: retry}
}

// poll — запущенные опрос и отправка ответов одного канала.
type poll struct {
	token   []byte
	cancel  context.CancelFunc
	done    chan struct{}
	replies chan reply
}

// stop останавливает канал и возвращает в очередь ответы, которые он не успел отправить.
func (r *poll) stop(log *slog.Logger) {
	r.cancel()
	<-r.done
	for {
		select {
		case rep := <-r.replies:
			requeue(log, rep.delivery)
		default:
			return
		}
	}
}

func (r *poll) exited() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// Run работает, пока не отменён ctx, и после потери соединения с базой подключается заново.
func (p *Pollers) Run(ctx context.Context) error {
	for {
		if err := p.lead(ctx); err != nil && ctx.Err() == nil {
			p.log.Warn("pollers stopped", slog.String("exception.message", err.Error()))
		}
		if !sleep(ctx, p.interval) {
			return nil
		}
	}
}

// lead держит отдельное соединение с базой и, пока на нём есть блокировка ведущего, управляет опросами каналов.
func (p *Pollers) lead(ctx context.Context) error {
	lock, closeLock, err := p.connect(ctx)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer closeLock()

	running := &channels{runs: map[uuid.UUID]*poll{}}
	var consumers sync.WaitGroup
	consumeCtx, stopConsume := context.WithCancel(ctx)
	defer func() {
		stopConsume()
		consumers.Wait()
		running.stopAll(p.log)
	}()

	leader, consuming := false, false
	for {
		if leader {
			if err := lock.Ping(ctx); err != nil {
				return fmt.Errorf("ping lock connection: %w", err)
			}
		} else {
			leader, err = lock.TryLockPollers(ctx, pollersLockKey)
			if err != nil {
				return fmt.Errorf("lock pollers: %w", err)
			}
			if leader {
				p.log.Info("pollers lock acquired")
			}
		}
		if leader {
			err := p.reconcile(ctx, running)
			switch {
			case err != nil && ctx.Err() == nil:
				p.log.Warn("reconcile pollers failed", slog.String("exception.message", err.Error()))
			case err == nil && !consuming:
				consuming = true
				consumers.Go(func() { p.out.consume(consumeCtx, running.route) })
			}
		}
		if !sleep(ctx, p.interval) {
			return nil
		}
	}
}

// channels — запущенные каналы ведущего, общие для reconcile и раздачи ответов.
type channels struct {
	mu   sync.Mutex
	runs map[uuid.UUID]*poll
}

// route кладёт ответ в очередь канала, очередь не переполняется, потому что ответов в работе не больше OutboundPrefetch.
func (c *channels) route(channelID uuid.UUID, r reply) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, ok := c.runs[channelID]
	if !ok || run.exited() {
		return false
	}
	select {
	case run.replies <- r:
		return true
	default:
		return false
	}
}

func (c *channels) stopAll(log *slog.Logger) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, r := range c.runs {
		r.stop(log)
		delete(c.runs, id)
	}
}

// reconcile запускает опросы новых каналов, останавливает опросы удалённых и выключенных, перезапускает каналы с новым токеном.
func (p *Pollers) reconcile(ctx context.Context, ch *channels) error {
	rows, err := p.q.ListActiveChannels(ctx)
	if err != nil {
		return fmt.Errorf("list active channels: %w", err)
	}
	rows = p.dropRemovedServices(ctx, rows)
	active := make(map[uuid.UUID][]byte, len(rows))
	for _, row := range rows {
		active[row.ID] = row.Token
	}
	ch.mu.Lock()
	defer ch.mu.Unlock()
	running := ch.runs
	for id, r := range running {
		if token, ok := active[id]; !ok || !bytes.Equal(token, r.token) || r.exited() {
			r.stop(p.log)
			delete(running, id)
		}
	}
	for id, encrypted := range active {
		if _, ok := running[id]; ok {
			continue
		}
		token, err := p.box.Decrypt(encrypted)
		if err != nil {
			p.log.Warn("start poller failed", slog.String("channel.id", id.String()), slog.String("exception.message", err.Error()))
			continue
		}
		running[id] = p.start(ctx, id, encrypted, token)
	}
	return nil
}

// dropRemovedServices удаляет каналы удалённых сервисов и возвращает остальные.
// Пока сервис владельцев отвечает ошибкой, каналы остаются: его сбой не должен останавливать опрос.
func (p *Pollers) dropRemovedServices(ctx context.Context, rows []sqlc.ListActiveChannelsRow) []sqlc.ListActiveChannelsRow {
	removed := map[uuid.UUID]bool{}
	kept := rows[:0]
	for _, row := range rows {
		gone, checked := removed[row.ServiceID]
		if !checked {
			_, err := p.owners.GetService(ctx, row.ServiceID)
			ae, ok := apperr.As(err)
			gone = ok && ae.Kind == apperr.KindNotFound
			if err != nil && !gone && ctx.Err() == nil {
				p.log.Warn("get service failed", slog.String("service.id", row.ServiceID.String()), slog.String("exception.message", err.Error()))
			}
			removed[row.ServiceID] = gone
		}
		if !gone {
			kept = append(kept, row)
			continue
		}
		log := p.log.With(slog.String("channel.id", row.ID.String()), slog.String("service.id", row.ServiceID.String()))
		if err := p.remove(ctx, row.ID); err != nil {
			log.Warn("remove channel failed", slog.String("exception.message", err.Error()))
			continue
		}
		log.Info("channel removed: service removed")
	}
	return kept
}

func (p *Pollers) start(ctx context.Context, id uuid.UUID, encrypted []byte, token string) *poll {
	ctx, cancel := context.WithCancel(ctx)
	r := &poll{token: encrypted, cancel: cancel, done: make(chan struct{}), replies: make(chan reply, OutboundPrefetch)}
	var wg sync.WaitGroup
	wg.Go(func() {
		defer cancel()
		p.poll(ctx, id, encrypted, token)
	})
	wg.Go(func() { p.out.send(ctx, id, token, r.replies) })
	go func() {
		wg.Wait()
		close(r.done)
	}()
	return r
}

// poll получает события канала и по порядку передаёт их на обработку, пока не отменён ctx или токен не стал недействительным.
func (p *Pollers) poll(ctx context.Context, id uuid.UUID, encrypted []byte, token string) {
	log := p.log.With(slog.String("channel.id", id.String()))
	ctx = logx.With(ctx, slog.String("channel.id", id.String()))
	var offset int64
	for ctx.Err() == nil {
		updates, err := p.tg.GetUpdates(ctx, token, offset)
		if invalidToken(err) {
			if err := p.q.DisableChannel(ctx, sqlc.DisableChannelParams{ID: id, Token: encrypted}); err != nil {
				log.Warn("disable channel failed", slog.String("exception.message", err.Error()))
				sleep(ctx, p.retry)
				continue
			}
			log.Warn("channel disabled: invalid token")
			return
		}
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("get updates failed", slog.String("exception.message", err.Error()))
			}
			sleep(ctx, p.retry)
			continue
		}
		for _, u := range updates {
			if !p.handleUntilDone(ctx, log, id, u) {
				return
			}
			offset = u.UpdateID + 1
		}
	}
}

// handleUntilDone повторяет обработку события, пока она не пройдёт, и возвращает false, если ctx отменили раньше.
// Ошибку apperr повтор не исправит, такое событие пропускается.
func (p *Pollers) handleUntilDone(ctx context.Context, log *slog.Logger, id uuid.UUID, u telegram.Update) bool {
	requestID := uuid.NewString()
	ctx = logx.With(httpx.WithRequestID(ctx, requestID), slog.Int64("telegram.update_id", u.UpdateID))
	log = log.With(slog.Int64("telegram.update_id", u.UpdateID), slog.String("http.request.header.x-request-id", requestID))
	for {
		err := p.handle(ctx, id, u)
		if err == nil {
			return true
		}
		if _, ok := apperr.As(err); ok {
			log.Warn("update skipped", slog.String("exception.message", err.Error()))
			return true
		}
		if ctx.Err() == nil {
			log.Warn("handle update failed", slog.String("exception.message", err.Error()))
		}
		if !sleep(ctx, p.retry) {
			return false
		}
	}
}

func invalidToken(err error) bool {
	ae, ok := apperr.As(err)
	return ok && ae.Kind == apperr.KindInvalid
}

// sleep ждёт d и возвращает false, если ctx отменили раньше.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
