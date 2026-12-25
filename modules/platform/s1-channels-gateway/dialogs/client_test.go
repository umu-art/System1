package dialogs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
)

func TestRemoveDialogs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/internal/dialogs/dialog/remove-batch", r.URL.Path)
		var req dialogsapi.RemoveDialogsRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, []string{a.String(), b.String()}, req.DialogIds)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL+"/", testutil.DiscardLog()).RemoveDialogs(t.Context(), []uuid.UUID{a, b}))
}

func TestRemoveDialogsUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	require.Error(t, New(srv.URL, testutil.DiscardLog()).RemoveDialogs(t.Context(), []uuid.UUID{uuid.New()}))
}

func TestCreateClient(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/client", r.URL.Path)
		var req dialogsapi.CreateClientRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, dialogsapi.CreateClientRequest{DisplayName: "Маша", Language: "ru"}, req)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dialogsapi.ClientDto{Id: id.String(), DisplayName: req.DisplayName})
	}))
	t.Cleanup(srv.Close)

	dto, err := New(srv.URL, testutil.DiscardLog()).CreateClient(t.Context(), dialogsapi.CreateClientRequest{DisplayName: "Маша", Language: "ru"})

	require.NoError(t, err)
	require.Equal(t, id.String(), dto.Id)
}

func TestUpdateClient(t *testing.T) {
	want := dialogsapi.UpdateClientRequest{ClientId: uuid.NewString(), DisplayName: "Маша", Language: "ru", Phone: "79161234567"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPut, r.Method)
		require.Equal(t, "/internal/dialogs/client", r.URL.Path)
		var req dialogsapi.UpdateClientRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, want, req)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL, testutil.DiscardLog()).UpdateClient(t.Context(), want))
}

func TestCreateDialog(t *testing.T) {
	clientID, serviceID, dialogID := uuid.New(), uuid.New(), uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/dialog", r.URL.Path)
		var req dialogsapi.CreateDialogRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, dialogsapi.CreateDialogRequest{
			ClientId: clientID.String(), ServiceId: serviceID.String(), Type: dialogsapi.DIALOGTYPE_PRIVATE,
		}, req)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dialogsapi.DialogDto{Id: dialogID.String()})
	}))
	t.Cleanup(srv.Close)

	dto, err := New(srv.URL, testutil.DiscardLog()).CreateDialog(t.Context(), dialogsapi.CreateDialogRequest{
		ClientId: clientID.String(), ServiceId: serviceID.String(), Type: dialogsapi.DIALOGTYPE_PRIVATE,
	})

	require.NoError(t, err)
	require.Equal(t, dialogID.String(), dto.Id)
}

func TestCreateMessage(t *testing.T) {
	sentAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	want := dialogsapi.CreateMessageRequest{
		DialogId:   uuid.NewString(),
		ClientId:   uuid.NewString(),
		Direction:  dialogsapi.MESSAGEDIRECTION_INBOUND,
		Text:       "Привет",
		ExternalId: "42",
		SentAt:     sentAt,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/message", r.URL.Path)
		var req dialogsapi.CreateMessageRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, want, req)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL, testutil.DiscardLog()).CreateMessage(t.Context(), want))
}

func TestCreateMessageStatusErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		kind   apperr.Kind
		retry  bool
	}{
		{status: http.StatusBadRequest, kind: apperr.KindInvalid},
		{status: http.StatusNotFound, kind: apperr.KindNotFound},
		{status: http.StatusUnprocessableEntity, kind: apperr.KindUnprocessable},
		{status: http.StatusNotImplemented, kind: apperr.KindNotImplemented},
		{status: http.StatusRequestTimeout, retry: true},
		{status: http.StatusTooManyRequests, retry: true},
		{status: http.StatusInternalServerError, retry: true},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(srv.Close)

			err := New(srv.URL, testutil.DiscardLog()).CreateMessage(t.Context(), dialogsapi.CreateMessageRequest{})

			require.Error(t, err)
			ae, ok := apperr.As(err)
			if tc.retry {
				require.False(t, ok)
				return
			}
			require.True(t, ok)
			require.Equal(t, tc.kind, ae.Kind)
		})
	}
}

func TestPassesRequestID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "req-1", r.Header.Get("X-Request-ID"))
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL, testutil.DiscardLog()).CreateMessage(httpx.WithRequestID(t.Context(), "req-1"), dialogsapi.CreateMessageRequest{}))
}

func TestReportMessageDelivery(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/message/delivery", r.URL.Path)
		var req dialogsapi.MessageDeliveryRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, dialogsapi.MessageDeliveryRequest{
			MessageId: id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_SENT, ExternalId: "4522",
		}, req)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	err := New(srv.URL, testutil.DiscardLog()).ReportMessageDelivery(t.Context(), dialogsapi.MessageDeliveryRequest{
		MessageId: id.String(), Result: dialogsapi.MESSAGEDELIVERYRESULT_SENT, ExternalId: "4522",
	})

	require.NoError(t, err)
}

func TestReportMessageDeliveryNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	err := New(srv.URL, testutil.DiscardLog()).ReportMessageDelivery(t.Context(), dialogsapi.MessageDeliveryRequest{
		MessageId: uuid.NewString(), Result: dialogsapi.MESSAGEDELIVERYRESULT_FAILED,
	})

	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindNotFound, ae.Kind)
}

func TestMarkDialogClientBlocked(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/dialog/client-blocked", r.URL.Path)
		var req dialogsapi.DialogRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, dialogsapi.DialogRequest{DialogId: id.String()}, req)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	require.NoError(t, New(srv.URL, testutil.DiscardLog()).MarkDialogClientBlocked(t.Context(), id))
}

func TestMarkDialogClientUnblocked(t *testing.T) {
	id := uuid.New()
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/dialogs/dialog/client-unblocked", r.URL.Path)
		var req dialogsapi.DialogRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, dialogsapi.DialogRequest{DialogId: id.String()}, req)
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	client := New(srv.URL, testutil.DiscardLog())

	require.NoError(t, client.MarkDialogClientUnblocked(t.Context(), id))

	status = http.StatusUnprocessableEntity
	ae, ok := apperr.As(client.MarkDialogClientUnblocked(t.Context(), id))
	require.True(t, ok)
	require.Equal(t, apperr.KindUnprocessable, ae.Kind)
}
