package access

import (
	"context"
	"fmt"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/s1-dialogs/store/sqlc"
)

type SendState struct {
	DialogStatus        string
	HasBlockedClient    bool
	HasRestrictedClient bool
}

func ReadSendState(ctx context.Context, q sqlc.Querier, dialog sqlc.DialogsDialog) (SendState, error) {
	clients, err := q.HasBlockedOrRestrictedClients(ctx, sqlc.HasBlockedOrRestrictedClientsParams{
		ServiceID: dialog.ServiceID,
		DialogID:  dialog.ID,
	})
	if err != nil {
		return SendState{}, fmt.Errorf("check blocked or restricted clients: %w", err)
	}
	return SendState{
		DialogStatus:        dialog.Status,
		HasBlockedClient:    clients.HasBlockedClient,
		HasRestrictedClient: clients.HasRestrictedClient,
	}, nil
}

func CanSendMessage(state SendState) (bool, dialogsapi.SendRestriction) {
	switch {
	case state.DialogStatus == string(dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT):
		return false, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT
	case state.HasBlockedClient:
		return false, dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED
	case state.HasRestrictedClient:
		return false, dialogsapi.SENDRESTRICTION_CLIENT_RESTRICTED
	default:
		return true, ""
	}
}
