package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
)

func TestDeleteServiceChannels(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodDelete, r.Method)
		require.Equal(t, "/api/channels-gateway/channel/by-service", r.URL.Path)
		require.Equal(t, id.String(), r.URL.Query().Get("serviceId"))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	err := New(srv.URL+"/", testutil.DiscardLog()).DeleteServiceChannels(t.Context(), id)

	require.NoError(t, err)
}

func TestDeleteServiceChannelsErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			t.Cleanup(srv.Close)

			err := New(srv.URL, testutil.DiscardLog()).DeleteServiceChannels(t.Context(), uuid.New())

			require.Error(t, err)
		})
	}
}

func TestDeleteServiceChannelsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	err := New(srv.URL, testutil.DiscardLog()).DeleteServiceChannels(t.Context(), uuid.New())

	require.Error(t, err)
}
