//go:build integration

package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
)

func TestCreateClient(t *testing.T) {
	env := setup(t)

	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/client", map[string]any{
		"displayName": "  Маша Иванова  ",
		"language":    "ru",
		"phone":       "",
	})

	require.Equal(t, http.StatusCreated, rec.Code)
	got := testutil.DecodeJSON[dialogsapi.ClientDto](t, rec)
	require.Equal(t, "Маша Иванова", got.DisplayName)
	require.Equal(t, "ru", got.Language)
	require.Empty(t, got.Phone)
	require.Empty(t, got.Email)
	require.False(t, got.Created.IsZero())

	var name string
	var phone, email *string
	err := env.pool.QueryRow(t.Context(),
		`select display_name, phone, email from dialogs.clients where id = $1`, uuid.MustParse(got.Id)).
		Scan(&name, &phone, &email)
	require.NoError(t, err)
	require.Equal(t, "Маша Иванова", name)
	require.Nil(t, phone)
	require.Nil(t, email)
}

func TestCreateClientInvalid(t *testing.T) {
	env := setup(t)

	tests := []struct {
		name string
		body any
	}{
		{"нет displayName", map[string]any{"language": "ru"}},
		{"displayName из пробелов", map[string]any{"displayName": "   "}},
		{"длинный displayName", map[string]any{"displayName": strings.Repeat("я", 256)}},
		{"длинный language", map[string]any{"displayName": "Маша", "language": strings.Repeat("r", 11)}},
		{"длинный phone", map[string]any{"displayName": "Маша", "phone": strings.Repeat("7", 51)}},
		{"длинный email", map[string]any{"displayName": "Маша", "email": strings.Repeat("m", 256)}},
		{"не JSON", "не JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/client", tt.body)

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestCreateClientMaxLength(t *testing.T) {
	env := setup(t)

	rec := testutil.Do(t, env.e, http.MethodPost, "/api/dialogs/client", map[string]any{
		"displayName": strings.Repeat("я", 255),
		"language":    strings.Repeat("r", 10),
		"phone":       strings.Repeat("7", 50),
		"email":       strings.Repeat("m", 255),
	})

	require.Equal(t, http.StatusCreated, rec.Code)
}
