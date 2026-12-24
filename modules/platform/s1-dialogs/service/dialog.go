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
	"system1/platform/s1-dialogs/access"
	"system1/platform/s1-dialogs/store/sqlc"
)

type Dialog struct {
	tx Tx
	q  sqlc.Querier
}

func NewDialog(tx Tx, q sqlc.Querier) *Dialog {
	return &Dialog{tx: tx, q: q}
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
		return dialogsapi.DialogDto{}, apperr.Unprocessable("client not found")
	}
	exists, err = s.q.ServiceExists(ctx, serviceID)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("check service: %w", err)
	}
	if !exists {
		return dialogsapi.DialogDto{}, apperr.Unprocessable("service not found")
	}

	var (
		dialog    sqlc.DialogsDialog
		clientIDs []uuid.UUID
		state     access.SendState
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
		state, err = access.ReadSendState(ctx, q, dialog)
		return err
	})
	if err != nil {
		return dialogsapi.DialogDto{}, pg.MapErr(err)
	}
	return dialogDto(dialog, clientIDs, state), nil
}

// Get возвращает неудалённый диалог сервиса.
func (s *Dialog) Get(ctx context.Context, id, serviceID uuid.UUID) (dialogsapi.DialogDto, error) {
	dialog, err := s.q.GetDialog(ctx, sqlc.GetDialogParams{ID: id, ServiceID: serviceID})
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("get dialog: %w", pg.MapErr(err))
	}
	clientIDs, err := s.q.ListDialogClientIDs(ctx, dialog.ID)
	if err != nil {
		return dialogsapi.DialogDto{}, fmt.Errorf("list dialog clients: %w", err)
	}
	state, err := access.ReadSendState(ctx, s.q, dialog)
	if err != nil {
		return dialogsapi.DialogDto{}, err
	}
	return dialogDto(dialog, clientIDs, state), nil
}

// List возвращает страницу неудалённых диалогов сервиса, сначала со свежими сообщениями, диалоги без сообщений в конце.
func (s *Dialog) List(ctx context.Context, serviceID uuid.UUID, clientID *uuid.UUID, status *dialogsapi.DialogStatus, page, size int32) (dialogsapi.DialogPageDto, error) {
	if clientID != nil {
		if _, err := s.q.GetServiceClient(ctx, sqlc.GetServiceClientParams{ClientID: *clientID, ServiceID: serviceID}); err != nil {
			return dialogsapi.DialogPageDto{}, fmt.Errorf("get service client: %w", pg.MapErr(err))
		}
	}
	var st *string
	if status != nil {
		v := string(*status)
		st = &v
	}
	rows, err := s.q.ListDialogs(ctx, sqlc.ListDialogsParams{
		ServiceID: serviceID,
		Status:    st,
		ClientID:  clientID,
		Skip:      int64(page) * int64(size),
		Size:      size,
	})
	if err != nil {
		return dialogsapi.DialogPageDto{}, fmt.Errorf("list dialogs: %w", err)
	}
	total, err := s.q.CountDialogs(ctx, sqlc.CountDialogsParams{ServiceID: serviceID, Status: st, ClientID: clientID})
	if err != nil {
		return dialogsapi.DialogPageDto{}, fmt.Errorf("count dialogs: %w", err)
	}
	items := make([]dialogsapi.DialogDto, len(rows))
	for i, row := range rows {
		items[i] = dialogDto(sqlc.DialogsDialog{
			ID:            row.ID,
			Created:       row.Created,
			Updated:       row.Updated,
			ServiceID:     row.ServiceID,
			Type:          row.Type,
			Status:        row.Status,
			LastMessageAt: row.LastMessageAt,
			Removed:       row.Removed,
		}, row.ClientIds, access.SendState{
			DialogStatus:        row.Status,
			HasBlockedClient:    row.HasBlockedClient,
			HasRestrictedClient: row.HasRestrictedClient,
		})
	}
	return dialogsapi.DialogPageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

// Remove мягко удаляет неудалённый диалог сервиса.
func (s *Dialog) Remove(ctx context.Context, id, serviceID uuid.UUID) error {
	n, err := s.q.RemoveDialog(ctx, sqlc.RemoveDialogParams{ID: id, ServiceID: serviceID})
	if err != nil {
		return fmt.Errorf("remove dialog: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("dialog not found")
	}
	return nil
}

// SetStatus меняет статус неудалённого диалога, повторный вызов ничего не меняет.
func (s *Dialog) SetStatus(ctx context.Context, id uuid.UUID, status dialogsapi.DialogStatus) error {
	n, err := s.q.SetDialogStatus(ctx, sqlc.SetDialogStatusParams{ID: id, Status: string(status)})
	if err != nil {
		return fmt.Errorf("set dialog status: %w", err)
	}
	if n == 0 {
		return apperr.Unprocessable("dialog not found")
	}
	return nil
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

func dialogDto(row sqlc.DialogsDialog, clientIDs []uuid.UUID, state access.SendState) dialogsapi.DialogDto {
	ids := make([]string, len(clientIDs))
	for i, id := range clientIDs {
		ids[i] = id.String()
	}
	canSend, restriction := access.CanSendMessage(state)
	return dialogsapi.DialogDto{
		Id:              row.ID.String(),
		ServiceId:       row.ServiceID.String(),
		ClientIds:       ids,
		Type:            dialogsapi.DialogType(row.Type),
		Status:          dialogsapi.DialogStatus(row.Status),
		CanSendMessage:  canSend,
		SendRestriction: restriction,
		LastMessageAt:   deref(row.LastMessageAt),
		Created:         row.Created,
	}
}
