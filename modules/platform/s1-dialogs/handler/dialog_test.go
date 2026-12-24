package handler_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

// withClientAndService задаёт существующего клиента и сервис, возвращает их id.
func withClientAndService(d *deps) (clientID, serviceID uuid.UUID) {
	clientID, serviceID = uuid.New(), uuid.New()
	d.q.clientExists = true
	d.q.serviceExists = true
	return clientID, serviceID
}

func postDialog(t *testing.T, d *deps, body map[string]any) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/dialog", body)
	return rec.Code, rec.Body.String()
}

func privateDialog(clientID, serviceID uuid.UUID) map[string]any {
	return map[string]any{"clientId": clientID, "serviceId": serviceID, "type": "private"}
}

func TestCreateDialog(t *testing.T) {
	d := newDeps()
	clientID, serviceID := withClientAndService(d)

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/dialog", privateDialog(clientID, serviceID))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[dialogsapi.DialogDto](t, rec)
	require.Equal(t, serviceID.String(), got.ServiceId)
	require.Equal(t, []string{clientID.String()}, got.ClientIds)
	require.Equal(t, dialogsapi.DIALOGTYPE_PRIVATE, got.Type)
	require.Equal(t, dialogsapi.DIALOGSTATUS_ACTIVE, got.Status)
	require.True(t, got.CanSendMessage)
	require.Equal(t, &sqlc.CreateDialogParams{ServiceID: serviceID, Type: "private"}, d.q.newDialog)
}

func TestCreateDialogReturnsExisting(t *testing.T) {
	d := newDeps()
	clientID, serviceID := withClientAndService(d)
	d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: serviceID, Type: "private", Status: "active", Created: created}
	d.q.dialogClients = []uuid.UUID{clientID}

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/dialog", privateDialog(clientID, serviceID))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, d.q.dialog.ID.String(), testutil.DecodeJSON[dialogsapi.DialogDto](t, rec).Id)
	require.Nil(t, d.q.newDialog)
}

func TestCreateDialogMissingClientOrService(t *testing.T) {
	t.Run("нет клиента", func(t *testing.T) {
		d := newDeps()
		_, serviceID := withClientAndService(d)
		d.q.clientExists = false

		code, body := postDialog(t, d, privateDialog(uuid.New(), serviceID))

		require.Equal(t, http.StatusUnprocessableEntity, code, body)
		require.Nil(t, d.q.newDialog)
	})
	t.Run("нет сервиса", func(t *testing.T) {
		d := newDeps()
		clientID, serviceID := withClientAndService(d)
		d.q.serviceExists = false

		code, body := postDialog(t, d, privateDialog(clientID, serviceID))

		require.Equal(t, http.StatusUnprocessableEntity, code, body)
		require.Nil(t, d.q.newDialog)
	})
}

func TestCreateDialogGroup(t *testing.T) {
	d := newDeps()
	clientID, serviceID := withClientAndService(d)

	code, body := postDialog(t, d, map[string]any{"clientId": clientID, "serviceId": serviceID, "type": "group"})

	require.Equal(t, http.StatusNotImplemented, code, body)
}

func TestCreateDialogInvalid(t *testing.T) {
	clientID, serviceID := uuid.New(), uuid.New()
	for name, body := range map[string]map[string]any{
		"нет clientId":      {"serviceId": serviceID, "type": "private"},
		"serviceId не uuid": {"clientId": clientID, "serviceId": "abc", "type": "private"},
		"неизвестный type":  {"clientId": clientID, "serviceId": serviceID, "type": "channel"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, resp := postDialog(t, d, body)

			require.Equal(t, http.StatusBadRequest, code, resp)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestCreateDialogDBError(t *testing.T) {
	d := newDeps()
	clientID, serviceID := withClientAndService(d)
	d.q.err = errors.New("connection refused")

	code, _ := postDialog(t, d, privateDialog(clientID, serviceID))

	require.Equal(t, http.StatusInternalServerError, code)
}

func removeDialogs(t *testing.T, d *deps, ids any) int {
	t.Helper()
	return testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/dialog/remove-batch", map[string]any{"dialogIds": ids}).Code
}

func TestRemoveDialogs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/dialogs/dialog/remove-batch",
		map[string]any{"dialogIds": []string{a.String(), b.String()}})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, []uuid.UUID{a, b}, d.q.removed)
}

func TestRemoveDialogsMaxBatch(t *testing.T) {
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	d := newDeps()

	require.Equal(t, http.StatusOK, removeDialogs(t, d, ids))
	require.Len(t, d.q.removed, 1000)
}

func TestRemoveDialogsInvalidRequest(t *testing.T) {
	tooMany := make([]string, 1001)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	for name, ids := range map[string]any{
		"missing":   nil,
		"empty":     []string{},
		"too many":  tooMany,
		"not uuid":  []string{uuid.NewString(), "abc"},
		"not array": "abc",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			require.Equal(t, http.StatusBadRequest, removeDialogs(t, d, ids))
			require.Zero(t, d.q.calls)
		})
	}
}

func TestRemoveDialogsDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	require.Equal(t, http.StatusInternalServerError, removeDialogs(t, d, []string{uuid.NewString()}))
}

func getDialog(t *testing.T, d *deps, id, serviceID string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/dialog?id="+id+"&serviceId="+serviceID, nil)
	return rec.Code, rec.Body.String()
}

func TestGetDialog(t *testing.T) {
	d := newDeps()
	lastMessageAt := created.Add(time.Minute)
	d.q.dialog = &sqlc.DialogsDialog{
		ID:            uuid.New(),
		ServiceID:     uuid.New(),
		Type:          "private",
		Status:        "client_blocked_bot",
		LastMessageAt: &lastMessageAt,
		Created:       created,
	}
	clientID := uuid.New()
	d.q.dialogClients = []uuid.UUID{clientID}
	dialog := d.q.dialog

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/dialog?id="+dialog.ID.String()+"&serviceId="+dialog.ServiceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.DialogDto{
		Id:              dialog.ID.String(),
		ServiceId:       dialog.ServiceID.String(),
		ClientIds:       []string{clientID.String()},
		Type:            dialogsapi.DIALOGTYPE_PRIVATE,
		Status:          dialogsapi.DIALOGSTATUS_CLIENT_BLOCKED_BOT,
		SendRestriction: dialogsapi.SENDRESTRICTION_CLIENT_BLOCKED_BOT,
		LastMessageAt:   lastMessageAt,
		Created:         created,
	}, testutil.DecodeJSON[dialogsapi.DialogDto](t, rec))
}

func TestDialogShowsSendRestriction(t *testing.T) {
	for restriction, set := range dialogStatesWithoutReply {
		t.Run(string(restriction), func(t *testing.T) {
			d := newDeps()
			clientID, dialogID := withDialog(d)
			set(d)
			serviceID := d.q.dialog.ServiceID
			d.q.clientExists, d.q.serviceExists = true, true
			d.q.dialogs = []sqlc.ListDialogsRow{{
				ID: dialogID, ServiceID: serviceID, Type: "private", Status: d.q.dialog.Status, Created: created,
				HasBlockedClient: d.q.blocked, HasRestrictedClient: d.q.restricted,
			}}
			server := d.server(t)

			byService := "?serviceId=" + serviceID.String()
			got := testutil.Do(t, server, http.MethodGet, "/api/dialogs/dialog"+byService+"&id="+dialogID.String(), nil)
			list := testutil.Do(t, server, http.MethodGet, "/api/dialogs/dialog/list"+byService, nil)
			webCreated := testutil.Do(t, server, http.MethodPost, "/api/dialogs/dialog", privateDialog(clientID, serviceID))
			internalCreated := testutil.Do(t, server, http.MethodPost, "/internal/dialogs/dialog", privateDialog(clientID, serviceID))

			for _, rec := range []*httptest.ResponseRecorder{got, list, webCreated, internalCreated} {
				require.Contains(t, rec.Body.String(), `"canSendMessage":false,"sendRestriction":"`+string(restriction)+`"`)
			}
		})
	}
}

func TestDialogWithoutSendRestriction(t *testing.T) {
	d := newDeps()
	_, dialogID := withDialog(d)

	code, body := getDialog(t, d, dialogID.String(), d.q.dialog.ServiceID.String())

	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, `"canSendMessage":true`)
	require.NotContains(t, body, "sendRestriction")
}

func TestGetDialogNotFound(t *testing.T) {
	d := newDeps()
	d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New()}

	code, body := getDialog(t, d, d.q.dialog.ID.String(), uuid.NewString())

	require.Equal(t, http.StatusNotFound, code, body)
}

func TestGetDialogInvalidID(t *testing.T) {
	for name, query := range map[string][2]string{
		"нет id":            {"", uuid.NewString()},
		"id не uuid":        {"abc", uuid.NewString()},
		"нет serviceId":     {uuid.NewString(), ""},
		"serviceId не uuid": {uuid.NewString(), "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, body := getDialog(t, d, query[0], query[1])

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestGetDialogDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	code, _ := getDialog(t, d, uuid.NewString(), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
}

func TestListDialogs(t *testing.T) {
	d := newDeps()
	serviceID, clientID := uuid.New(), uuid.New()
	d.q.serviceClient = &sqlc.GetServiceClientRow{ClientID: clientID, ServiceID: serviceID}
	d.q.dialogs = []sqlc.ListDialogsRow{
		{ID: uuid.New(), ServiceID: serviceID, Type: "private", Status: "active", Created: created, ClientIds: []uuid.UUID{clientID}},
	}
	row := d.q.dialogs[0]

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/dialog/list?serviceId="+serviceID.String()+
		"&clientId="+clientID.String()+"&status=active&page=1&size=10", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.DialogPageDto{
		Items: []dialogsapi.DialogDto{{
			Id:             row.ID.String(),
			ServiceId:      serviceID.String(),
			ClientIds:      []string{clientID.String()},
			Type:           dialogsapi.DIALOGTYPE_PRIVATE,
			Status:         dialogsapi.DIALOGSTATUS_ACTIVE,
			CanSendMessage: true,
			Created:        created,
		}},
		Page:  1,
		Size:  10,
		Total: 1,
	}, testutil.DecodeJSON[dialogsapi.DialogPageDto](t, rec))
	require.Equal(t, sqlc.ListDialogsParams{
		ServiceID: serviceID,
		Status:    ptr("active"),
		ClientID:  &clientID,
		Skip:      10,
		Size:      10,
	}, *d.q.listDialogs)
	require.Equal(t, sqlc.CountDialogsParams{ServiceID: serviceID, Status: ptr("active"), ClientID: &clientID}, *d.q.countDialogs)
}

func TestListDialogsClientOfAnotherService(t *testing.T) {
	d := newDeps()
	clientID := uuid.New()
	d.q.serviceClient = &sqlc.GetServiceClientRow{ClientID: clientID, ServiceID: uuid.New()}

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/dialog/list?serviceId="+uuid.NewString()+"&clientId="+clientID.String(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Nil(t, d.q.listDialogs)
}

func TestListDialogsDefaults(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/dialog/list?serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.DialogPageDto{Items: []dialogsapi.DialogDto{}, Page: 0, Size: 20, Total: 0},
		testutil.DecodeJSON[dialogsapi.DialogPageDto](t, rec))
	require.Equal(t, sqlc.ListDialogsParams{ServiceID: serviceID, Size: 20}, *d.q.listDialogs)
}

func TestListDialogsInvalid(t *testing.T) {
	serviceID := uuid.NewString()
	for name, query := range map[string]string{
		"нет serviceId":      "",
		"serviceId не uuid":  "serviceId=abc",
		"clientId не uuid":   "serviceId=" + serviceID + "&clientId=abc",
		"неизвестный status": "serviceId=" + serviceID + "&status=removed",
		"page меньше 0":      "serviceId=" + serviceID + "&page=-1",
		"size больше 100":    "serviceId=" + serviceID + "&size=101",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/dialog/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, d.q.calls)
		})
	}
}

func TestListDialogsDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/dialog/list?serviceId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func deleteDialog(t *testing.T, d *deps, id, serviceID string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodDelete, "/api/dialogs/dialog?id="+id+"&serviceId="+serviceID, nil)
	return rec.Code, rec.Body.String()
}

func TestDeleteDialog(t *testing.T) {
	d := newDeps()
	d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New(), Type: "private", Status: "active", Created: created}

	code, body := deleteDialog(t, d, d.q.dialog.ID.String(), d.q.dialog.ServiceID.String())

	require.Equal(t, http.StatusNoContent, code, body)
	require.Empty(t, body)
	require.True(t, d.q.dialog.Removed)
}

func TestDeleteDialogNotFound(t *testing.T) {
	for name, removed := range map[string]bool{"чужой сервис": false, "уже удалён": true} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New(), Removed: removed}
			serviceID := d.q.dialog.ServiceID.String()
			if !removed {
				serviceID = uuid.NewString()
			}

			code, body := deleteDialog(t, d, d.q.dialog.ID.String(), serviceID)

			require.Equal(t, http.StatusNotFound, code, body)
			require.Equal(t, removed, d.q.dialog.Removed)
		})
	}
}

func TestDeleteDialogInvalidID(t *testing.T) {
	for name, query := range map[string][2]string{
		"нет id":            {"", uuid.NewString()},
		"id не uuid":        {"abc", uuid.NewString()},
		"нет serviceId":     {uuid.NewString(), ""},
		"serviceId не uuid": {uuid.NewString(), "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, body := deleteDialog(t, d, query[0], query[1])

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestDeleteDialogDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	code, _ := deleteDialog(t, d, uuid.NewString(), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
}

func postDialogRequest(t *testing.T, d *deps, path string, body any) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodPost, path, body)
	return rec.Code, rec.Body.String()
}

func TestMarkDialogClientBlocked(t *testing.T) {
	for _, status := range []string{"active", "client_blocked_bot"} {
		t.Run(status, func(t *testing.T) {
			d := newDeps()
			d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New(), Status: status}

			code, body := postDialogRequest(t, d, "/internal/dialogs/dialog/client-blocked", map[string]any{"dialogId": d.q.dialog.ID})

			require.Equal(t, http.StatusOK, code, body)
			require.Empty(t, body)
			require.Equal(t, "client_blocked_bot", d.q.dialog.Status)
		})
	}
}

func TestMarkDialogNotFound(t *testing.T) {
	for _, path := range []string{"/internal/dialogs/dialog/client-blocked", "/internal/dialogs/dialog/client-unblocked"} {
		for name, removed := range map[string]bool{"нет диалога": false, "диалог удалён": true} {
			t.Run(path+" "+name, func(t *testing.T) {
				d := newDeps()
				d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New(), Status: "active", Removed: removed}
				id := d.q.dialog.ID
				if !removed {
					id = uuid.New()
				}

				code, body := postDialogRequest(t, d, path, map[string]any{"dialogId": id})

				require.Equal(t, http.StatusUnprocessableEntity, code, body)
				require.Equal(t, "active", d.q.dialog.Status)
			})
		}
	}
}

func TestMarkDialogInvalid(t *testing.T) {
	for _, path := range []string{"/internal/dialogs/dialog/client-blocked", "/internal/dialogs/dialog/client-unblocked"} {
		for name, body := range map[string]any{
			"нет dialogId":     map[string]any{},
			"dialogId не uuid": map[string]any{"dialogId": "abc"},
			"не JSON":          "не JSON",
		} {
			t.Run(path+" "+name, func(t *testing.T) {
				d := newDeps()

				code, resp := postDialogRequest(t, d, path, body)

				require.Equal(t, http.StatusBadRequest, code, resp)
				require.Zero(t, d.q.calls)
			})
		}
	}
}

func TestMarkDialogDBError(t *testing.T) {
	for _, path := range []string{"/internal/dialogs/dialog/client-blocked", "/internal/dialogs/dialog/client-unblocked"} {
		t.Run(path, func(t *testing.T) {
			d := newDeps()
			d.q.err = errors.New("connection refused")

			code, _ := postDialogRequest(t, d, path, map[string]any{"dialogId": uuid.New()})

			require.Equal(t, http.StatusInternalServerError, code)
		})
	}
}

func TestMarkDialogClientUnblocked(t *testing.T) {
	for _, status := range []string{"client_blocked_bot", "active"} {
		t.Run(status, func(t *testing.T) {
			d := newDeps()
			d.q.dialog = &sqlc.DialogsDialog{ID: uuid.New(), ServiceID: uuid.New(), Status: status}

			code, body := postDialogRequest(t, d, "/internal/dialogs/dialog/client-unblocked", map[string]any{"dialogId": d.q.dialog.ID})

			require.Equal(t, http.StatusOK, code, body)
			require.Empty(t, body)
			require.Equal(t, "active", d.q.dialog.Status)
		})
	}
}
