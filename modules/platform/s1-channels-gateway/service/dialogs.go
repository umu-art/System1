package service

import (
	"context"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
)

// Dialogs — вызовы сервиса диалогов, которые нужны шлюзу.
type Dialogs interface {
	RemoveDialogs(ctx context.Context, ids []uuid.UUID) error
	CreateClient(ctx context.Context, req dialogsapi.CreateClientRequest) (dialogsapi.ClientDto, error)
	UpdateClient(ctx context.Context, req dialogsapi.UpdateClientRequest) error
	CreateDialog(ctx context.Context, req dialogsapi.CreateDialogRequest) (dialogsapi.DialogDto, error)
	CreateMessage(ctx context.Context, req dialogsapi.CreateMessageRequest) error
	ReportMessageDelivery(ctx context.Context, req dialogsapi.MessageDeliveryRequest) error
	MarkDialogClientBlocked(ctx context.Context, dialogID uuid.UUID) error
	MarkDialogClientUnblocked(ctx context.Context, dialogID uuid.UUID) error
}
