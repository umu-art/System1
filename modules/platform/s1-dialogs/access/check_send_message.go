package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/internal/apperr"
)

const dialogNotFound = "dialog not found"

func (c *Checker) CheckSendMessage(ctx context.Context, user sharedaccess.User, dialogID uuid.UUID) error {
	dialog, err := c.q.GetDialogByID(ctx, dialogID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound(dialogNotFound)
	}
	if err != nil {
		return fmt.Errorf("get dialog: %w", err)
	}
	visible, err := c.CanUserSeeService(ctx, user, dialog.ServiceID)
	if err != nil {
		return err
	}
	if !visible {
		return apperr.NotFound(dialogNotFound)
	}
	return nil
}
