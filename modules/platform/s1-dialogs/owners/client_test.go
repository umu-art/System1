package owners

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
)

func TestGetService(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/owners/service", r.URL.Path)
		require.Equal(t, id.String(), r.URL.Query().Get("id"))
		_ = json.NewEncoder(w).Encode(ownersapi.ServiceDto{Id: id.String(), Name: "Сервис"})
	}))
	t.Cleanup(srv.Close)

	got, err := New(srv.URL+"/", testutil.DiscardLog()).GetService(t.Context(), id)

	require.NoError(t, err)
	require.Equal(t, id.String(), got.Id)
	require.Equal(t, "Сервис", got.Name)
}

func TestGetServiceErrors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		notFound bool
	}{
		{"нет сервиса", http.StatusNotFound, true},
		{"ошибка сервиса владельцев", http.StatusInternalServerError, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(srv.Close)

			_, err := New(srv.URL, testutil.DiscardLog()).GetService(t.Context(), uuid.New())

			require.Error(t, err)
			ae, ok := apperr.As(err)
			require.Equal(t, tt.notFound, ok && ae.Kind == apperr.KindNotFound)
		})
	}
}
