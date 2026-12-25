package service

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"system1/platform/internal/pg"
	"system1/platform/s1-dialogs/store/sqlc"
)

type Tx func(ctx context.Context, fn func(q sqlc.Querier) error) error

func NewTx(pool *pgxpool.Pool) Tx {
	return func(ctx context.Context, fn func(q sqlc.Querier) error) error {
		return pg.InTx(ctx, pool, func(tx pgx.Tx) error {
			return fn(sqlc.New(tx))
		})
	}
}
