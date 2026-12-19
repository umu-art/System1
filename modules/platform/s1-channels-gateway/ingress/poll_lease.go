package ingress

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"system1/platform/s1-channels-gateway/store/sqlc"
)

var errLeaseLost = errors.New("poll lease lost")

type pollLease struct {
	ChannelID uuid.UUID
	Owner     uuid.UUID
	Cursor    string
}

func claimPollLease(ctx context.Context, q sqlc.Querier, platforms []string) (pollLease, bool, error) {
	owner := uuid.New()
	row, err := q.ClaimPollLease(ctx, sqlc.ClaimPollLeaseParams{
		Owner:        owner,
		LeaseSeconds: pollLeaseDuration.Seconds(),
		Platforms:    platforms,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return pollLease{}, false, nil
	}
	if err != nil {
		return pollLease{}, false, fmt.Errorf("claim poll lease: %w", err)
	}
	return pollLease{ChannelID: row.ChannelID, Owner: owner, Cursor: row.Cursor}, true, nil
}

func (l pollLease) extend(ctx context.Context, q sqlc.Querier) (bool, error) {
	n, err := q.ExtendPollLease(ctx, sqlc.ExtendPollLeaseParams{
		ChannelID:    l.ChannelID,
		Owner:        l.Owner,
		LeaseSeconds: pollLeaseDuration.Seconds(),
	})
	if err != nil {
		return false, fmt.Errorf("extend poll lease: %w", err)
	}
	return n > 0, nil
}

func (l pollLease) saveCursor(ctx context.Context, db sqlc.DBTX, cursor string) error {
	n, err := sqlc.New(db).SavePollCursor(ctx, sqlc.SavePollCursorParams{
		ChannelID: l.ChannelID,
		Owner:     l.Owner,
		Cursor:    cursor,
	})
	if err != nil {
		return fmt.Errorf("save poll cursor: %w", err)
	}
	if n == 0 {
		return errLeaseLost
	}
	return nil
}

func (l pollLease) release(ctx context.Context, q sqlc.Querier) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pollReleaseTimeout)
	defer cancel()
	if err := q.ReleasePollLease(ctx, sqlc.ReleasePollLeaseParams{ChannelID: l.ChannelID, Owner: l.Owner}); err != nil {
		return fmt.Errorf("release poll lease: %w", err)
	}
	return nil
}
