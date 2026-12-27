package app

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type database struct {
	queries       sqlc.Querier
	accessQueries accesssqlc.Querier
	ping          func(ctx context.Context) error
}

func newDatabase(pool *pgxpool.Pool) database {
	return database{
		queries:       sqlc.New(pool),
		accessQueries: accesssqlc.New(pool),
		ping:          pool.Ping,
	}
}
