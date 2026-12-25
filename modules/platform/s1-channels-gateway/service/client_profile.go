package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

func (s *Inbox) updateClientProfileIfChanged(ctx context.Context, clientID uuid.UUID, msg messenger.Message) {
	if err := s.compareAndUpdateClientProfile(ctx, clientID, msg); err != nil {
		s.log.WarnContext(ctx, "client profile not updated", slog.String("exception.message", err.Error()))
	}
}

func (s *Inbox) compareAndUpdateClientProfile(ctx context.Context, clientID uuid.UUID, msg messenger.Message) error {
	stored, err := s.q.GetClientProfile(ctx, clientID)
	if err != nil {
		return fmt.Errorf("get client profile: %w", err)
	}
	req, changed := clientProfileChange(clientID, stored, msg)
	if !changed {
		return nil
	}
	return s.dialogs.UpdateClient(ctx, req)
}

func clientProfileChange(clientID uuid.UUID, stored sqlc.GetClientProfileRow, msg messenger.Message) (dialogsapi.UpdateClientRequest, bool) {
	if msg.DisplayName == "" {
		return dialogsapi.UpdateClientRequest{}, false
	}
	storedLanguage := stringOrEmpty(stored.Language)
	newLanguage := language(msg.Language)
	if newLanguage == "" {
		newLanguage = storedLanguage
	}
	if msg.DisplayName == stored.DisplayName && newLanguage == storedLanguage {
		return dialogsapi.UpdateClientRequest{}, false
	}
	return dialogsapi.UpdateClientRequest{
		ClientId:    clientID.String(),
		DisplayName: msg.DisplayName,
		Language:    newLanguage,
		Phone:       stringOrEmpty(stored.Phone),
		Email:       stringOrEmpty(stored.Email),
	}, true
}

func stringOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
