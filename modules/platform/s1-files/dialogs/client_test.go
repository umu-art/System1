package dialogs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
)

func TestGetDialog(t *testing.T) {
	id, serviceID := uuid.New(), uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/api/dialogs/dialog", r.URL.Path)
		require.Equal(t, id.String(), r.URL.Query().Get("id"))
		require.Equal(t, serviceID.String(), r.URL.Query().Get("serviceId"))
		_ = json.NewEncoder(w).Encode(dialogsapi.DialogDto{Id: id.String(), ServiceId: serviceID.String()})
	}))
	t.Cleanup(srv.Close)

	got, err := New(srv.URL+"/", testutil.DiscardLog()).GetDialog(t.Context(), id, serviceID)

	require.NoError(t, err)
	require.Equal(t, id.String(), got.Id)
	require.Equal(t, serviceID.String(), got.ServiceId)
}

func TestGetDialogErrors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		notFound bool
	}{
		{"нет диалога", http.StatusNotFound, true},
		{"ошибка сервиса диалогов", http.StatusInternalServerError, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(srv.Close)

			_, err := New(srv.URL, testutil.DiscardLog()).GetDialog(t.Context(), uuid.New(), uuid.New())

			require.Error(t, err)
			ae, ok := apperr.As(err)
			require.Equal(t, tt.notFound, ok && ae.Kind == apperr.KindNotFound)
		})
	}
}

func TestPassesRequestID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "req-1", r.Header.Get("X-Request-ID"))
		_ = json.NewEncoder(w).Encode(dialogsapi.DialogDto{})
	}))
	t.Cleanup(srv.Close)

	_, err := New(srv.URL, testutil.DiscardLog()).GetDialog(httpx.WithRequestID(t.Context(), "req-1"), uuid.New(), uuid.New())

	require.NoError(t, err)
}
