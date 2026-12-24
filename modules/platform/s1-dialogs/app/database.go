package app

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/s1-dialogs/service"
	"system1/platform/s1-dialogs/store/sqlc"
)

type database struct {
	queries sqlc.Querier
	tx      service.Tx
	ping    func(ctx context.Context) error
}

func newDatabase(pool *pgxpool.Pool) database {
	return database{
		queries: sqlc.New(pool),
		tx:      service.NewTx(pool),
		ping:    pool.Ping,
	}
}
