package service

import (
	"context"

	"github.com/google/uuid"
)

// Dialogs — вызовы сервиса диалогов, которые нужны шлюзу.
type Dialogs interface {
	RemoveDialogs(ctx context.Context, ids []uuid.UUID) error
}
