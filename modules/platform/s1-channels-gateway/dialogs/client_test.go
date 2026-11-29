package dialogs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
)

func TestRemoveDialogs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/dialogs/dialog/remove-batch", r.URL.Path)
		var req dialogsapi.RemoveDialogsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, []string{a.String(), b.String()}, req.DialogIds)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL+"/").RemoveDialogs(t.Context(), []uuid.UUID{a, b}))
}

func TestRemoveDialogsUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	require.Error(t, New(srv.URL).RemoveDialogs(t.Context(), []uuid.UUID{uuid.New()}))
}
