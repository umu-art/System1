package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-dialogs/store/sqlc"
)

type Dialog struct {
	tx     Tx
	q      sqlc.Querier
	owners Owners
}

func NewDialog(tx Tx, q sqlc.Querier, owners Owners) *Dialog {
	return &Dialog{tx: tx, q: q, owners: owners}
}

// Create возвращает неудалённый личный диалог клиента в сервисе, а если его нет — создаёт.
func (s *Dialog) Create(ctx context.Context, clientID, serviceID uuid.UUID, typ dialogsapi.DialogType) (dialogsapi.DialogDto, error) {
	if typ == dialogsapi.DIALOGTYPE_GROUP {
		return dialogsapi.DialogDto{}, apperr.NotImplemented()
	}
	exists, err := s.q.ClientExists(ctx, clientID)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("check client: %w", err)
	}
	if !exists {
		return dialogsapi.DialogDto{}, apperr.NotFound("client not found")
	}
	if _, err := s.owners.GetService(ctx, serviceID); err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("get service: %w", err)
	}

	var (
		dialog    sqlc.DialogsDialog
		clientIDs []uuid.UUID
	)
	err = s.tx(ctx, func(q sqlc.Querier) error {
		sc := sqlc.CreateServiceClientParams{ServiceID: serviceID, ClientID: clientID}
		if err := q.CreateServiceClient(ctx, sc); err != nil {
			return fmt.Errorf("create service client: %w", err)
		}
		if _, err := q.LockServiceClient(ctx, sqlc.LockServiceClientParams(sc)); err != nil {
			return fmt.Errorf("lock service client: %w", err)
		}
		var err error
		dialog, err = q.FindPrivateDialog(ctx, sqlc.FindPrivateDialogParams(sc))
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if dialog, err = s.createPrivate(ctx, q, clientID, serviceID); err != nil {
				return err
			}
		case err != nil:
			return fmt.Errorf("find private dialog: %w", err)
		}
		if clientIDs, err = q.ListDialogClientIDs(ctx, dialog.ID); err != nil {
			return fmt.Errorf("list dialog clients: %w", err)
		}
		return nil
	})
	if err != nil {
		return dialogsapi.DialogDto{}, pg.MapErr(err)
	}
	return dialogDto(dialog, clientIDs), nil
}

func (s *Dialog) Get(ctx context.Context, id, serviceID uuid.UUID) (dialogsapi.DialogDto, error) {
	dialog, err := s.q.GetDialog(ctx, sqlc.GetDialogParams{ID: id, ServiceID: serviceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return dialogsapi.DialogDto{}, apperr.NotFound("dialog not found")
	}
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: %w", err)
	}
	clientIDs, err := s.q.ListDialogClientIDs(ctx, dialog.ID)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("list dialog clients: %w", err)
	}
	return dialogDto(dialog, clientIDs), nil
}

// RemoveBatch мягко удаляет диалоги, уже удалённые и несуществующие пропускает.
func (s *Dialog) RemoveBatch(ctx context.Context, ids []uuid.UUID) error {
	if err := s.q.RemoveDialogs(ctx, ids); err != nil {
		return fmt.Errorf("remove dialogs: %w", err)
	}
	return nil
}

func (s *Dialog) createPrivate(ctx context.Context, q sqlc.Querier, clientID, serviceID uuid.UUID) (sqlc.DialogsDialog, error) {
	dialog, err := q.CreateDialog(ctx, sqlc.CreateDialogParams{
		ServiceID: serviceID,
		Type:      string(dialogsapi.DIALOGTYPE_PRIVATE),
	})
	if err != nil {
		return sqlc.DialogsDialog{}, fmt.Errorf("create dialog: %w", err)
	}
	if err := q.AddDialogClient(ctx, sqlc.AddDialogClientParams{DialogID: dialog.ID, ClientID: clientID}); err != nil {
		return sqlc.DialogsDialog{}, fmt.Errorf("add dialog client: %w", err)
	}
	return dialog, nil
}

func dialogDto(row sqlc.DialogsDialog, clientIDs []uuid.UUID) dialogsapi.DialogDto {
	ids := make([]string, len(clientIDs))
	for i, id := range clientIDs {
		ids[i] = id.String()
	}
	return dialogsapi.DialogDto{
		Id:            row.ID.String(),
		ServiceId:     row.ServiceID.String(),
		ClientIds:     ids,
		Type:          dialogsapi.DialogType(row.Type),
		Status:        dialogsapi.DialogStatus(row.Status),
		LastMessageAt: deref(row.LastMessageAt),
		Created:       row.Created,
	}
}
