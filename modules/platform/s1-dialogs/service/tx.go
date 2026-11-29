package service

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/internal/pg"
	"system1/platform/s1-dialogs/store/sqlc"
)

// Tx выполняет fn в одной транзакции, fn работает с базой через запросы этой транзакции.
type Tx func(ctx context.Context, fn func(q sqlc.Querier) error) error

// NewTx открывает транзакции в пуле pool.
func NewTx(pool *pgxpool.Pool) Tx {
	return func(ctx context.Context, fn func(q sqlc.Querier) error) error {
		return pg.InTx(ctx, pool, func(tx pgx.Tx) error {
			return fn(sqlc.New(tx))
		})
	}
}
