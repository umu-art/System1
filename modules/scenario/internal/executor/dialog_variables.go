package executor

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type dialogVariables struct {
	values  map[string]any
	version int64
	dirty   bool
}

func (r *run) loadDialogVariables(ctx context.Context, db rowQuerier) error {
	if r.Recipient.DialogID == "" {
		return nil
	}
	state := dialogVariables{values: map[string]any{}}
	err := db.QueryRow(ctx, `SELECT variables, version FROM workflow.dialog_variables
        WHERE service_id = $1 AND dialog_id = $2`, r.ServiceID, r.Recipient.DialogID).Scan(&state.values, &state.version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("load dialog variables: %w", err)
	}
	r.Dialog = state
	return nil
}

func (r *run) saveDialogVariables(ctx context.Context, tx pgx.Tx) error {
	if !r.Dialog.dirty {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO workflow.dialog_variables AS saved (service_id, dialog_id, variables, version)
        VALUES ($1, $2, $3, 1)
        ON CONFLICT (service_id, dialog_id) DO UPDATE
        SET variables = excluded.variables, version = saved.version + 1
        WHERE saved.version = $4`, r.ServiceID, r.Recipient.DialogID, r.Dialog.values, r.Dialog.version)
	if err != nil {
		return fmt.Errorf("save dialog variables: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.New("dialog variables changed during workflow execution")
	}
	return nil
}
