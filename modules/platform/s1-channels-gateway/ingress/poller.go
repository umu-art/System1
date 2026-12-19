package ingress

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/s1-channels-gateway/channels"
	"system1/platform/s1-channels-gateway/queue"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

const (
	pollTerm           = 10 * time.Minute
	pollTermJitter     = 2 * time.Minute
	pollClaimInterval  = time.Second
	pollWait           = 25 * time.Second
	pollHeartbeat      = 10 * time.Second
	pollLeaseDuration  = 30 * time.Second
	pollReleaseTimeout = 5 * time.Second
	pollBackoffFirst   = time.Second
	pollBackoffMax     = 30 * time.Second
)

type PollerConfig struct {
	Platforms    []string
	PublicDomain string
}

type Poller struct {
	pool   *pgxpool.Pool
	q      *sqlc.Queries
	inbox  *queue.Inbox
	opener *channels.Opener
	wake   func()
	log    *slog.Logger
	cfg    PollerConfig
}

func NewPoller(pool *pgxpool.Pool, inbox *queue.Inbox, opener *channels.Opener, wake func(), log *slog.Logger, cfg PollerConfig) (*Poller, error) {
	if cfg.PublicDomain == "" {
		return nil, errors.New("poller config: public domain is empty")
	}
	return &Poller{pool: pool, q: sqlc.New(pool), inbox: inbox, opener: opener, wake: wake, log: log, cfg: cfg}, nil
}

func (p *Poller) Run(ctx context.Context) error {
	if len(p.cfg.Platforms) == 0 {
		return nil
	}
	var holders sync.WaitGroup
	defer holders.Wait()
	ticker := time.NewTicker(pollClaimInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		p.claimFree(ctx, &holders)
	}
}

func (p *Poller) claimFree(ctx context.Context, holders *sync.WaitGroup) {
	for ctx.Err() == nil {
		lease, ok, err := claimPollLease(ctx, p.q, p.cfg.Platforms)
		if err != nil {
			if ctx.Err() == nil {
				p.log.WarnContext(ctx, "claim poll lease failed", slog.String("exception.message", err.Error()))
			}
			return
		}
		if !ok {
			return
		}
		holders.Go(func() { p.hold(ctx, lease) })
	}
}
