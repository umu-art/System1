package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

func TestClientProfileChange(t *testing.T) {
	id := uuid.New()
	ru, phone, email := "ru", "79161234567", "masha@example.com"
	stored := sqlc.GetClientProfileRow{DisplayName: "Маша", Language: &ru}
	withContacts := sqlc.GetClientProfileRow{DisplayName: "Маша", Language: &ru, Phone: &phone, Email: &email}
	update := func(name, language string) dialogsapi.UpdateClientRequest {
		return dialogsapi.UpdateClientRequest{ClientId: id.String(), DisplayName: name, Language: language}
	}
	for _, tc := range []struct {
		name     string
		stored   sqlc.GetClientProfileRow
		newName  string
		language string
		want     dialogsapi.UpdateClientRequest
		changed  bool
	}{
		{name: "changed name", stored: stored, newName: "Мария", language: "ru", want: update("Мария", "ru"), changed: true},
		{name: "changed language", stored: stored, newName: "Маша", language: "en", want: update("Маша", "en"), changed: true},
		{name: "nothing changed", stored: stored, newName: "Маша", language: "ru"},
		{name: "no name", stored: stored, language: "en"},
		{name: "no language", stored: stored, newName: "Мария", want: update("Мария", "ru"), changed: true},
		{name: "too long language", stored: stored, newName: "Маша", language: "abcdefghijk"},
		{name: "language given first time", stored: sqlc.GetClientProfileRow{DisplayName: "Маша"}, newName: "Маша", language: "ru", want: update("Маша", "ru"), changed: true},
		{
			name: "phone and email kept", stored: withContacts, newName: "Мария", language: "ru", changed: true,
			want: dialogsapi.UpdateClientRequest{ClientId: id.String(), DisplayName: "Мария", Language: "ru", Phone: phone, Email: email},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := clientProfileChange(id, tc.stored, messenger.Message{DisplayName: tc.newName, Language: tc.language})

			require.Equal(t, tc.changed, changed)
			require.Equal(t, tc.want, got)
		})
	}
}
