package app

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/s1-channels-gateway/store/sqlc"
)

type database struct {
	queries sqlc.Querier
	ping    func(ctx context.Context) error
}

func newDatabase(pool *pgxpool.Pool) database {
	return database{
		queries: sqlc.New(pool),
		ping:    pool.Ping,
	}
}
