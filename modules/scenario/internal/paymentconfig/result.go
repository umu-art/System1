package paymentconfig

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// LockResult orders the start of a refund and acceptance of the paid event in the shared database.
func LockResult(ctx context.Context, tx pgx.Tx, paymentID string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 1))", paymentID)
	return err
}
