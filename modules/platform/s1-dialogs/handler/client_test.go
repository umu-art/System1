package handler_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/store/sqlc"
)

func TestCreateClient(t *testing.T) {
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client", map[string]any{
		"displayName": "  Маша Иванова  ",
		"language":    "ru",
		"phone":       "",
	})

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[dialogsapi.ClientDto](t, rec)
	require.Equal(t, "Маша Иванова", got.DisplayName)
	require.Equal(t, "ru", got.Language)
	require.Empty(t, got.Phone)
	require.Empty(t, got.Email)
	require.Equal(t, created, got.Created)
	require.Equal(t, "Маша Иванова", d.q.newClient.DisplayName)
	require.Equal(t, "ru", *d.q.newClient.Language)
	require.Nil(t, d.q.newClient.Phone)
	require.Nil(t, d.q.newClient.Email)
}

func TestCreateClientMaxLength(t *testing.T) {
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client", map[string]any{
		"displayName": strings.Repeat("я", 255),
		"language":    strings.Repeat("r", 10),
		"phone":       strings.Repeat("7", 50),
		"email":       strings.Repeat("m", 255),
	})

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func TestCreateClientInvalid(t *testing.T) {
	for name, body := range map[string]any{
		"нет displayName":         map[string]any{"language": "ru"},
		"displayName из пробелов": map[string]any{"displayName": "   "},
		"длинный displayName":     map[string]any{"displayName": strings.Repeat("я", 256)},
		"длинный language":        map[string]any{"displayName": "Маша", "language": strings.Repeat("r", 11)},
		"длинный phone":           map[string]any{"displayName": "Маша", "phone": strings.Repeat("7", 51)},
		"длинный email":           map[string]any{"displayName": "Маша", "email": strings.Repeat("m", 256)},
		"не JSON":                 "не JSON",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client", body)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, d.q.calls)
		})
	}
}

func TestCreateClientDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client", map[string]any{"displayName": "Маша"})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestUpdateClient(t *testing.T) {
	d := newDeps()
	d.q.client = &sqlc.DialogsClient{
		ID:          uuid.New(),
		Created:     created,
		DisplayName: "Маша",
		Language:    ptr("ru"),
		Phone:       ptr("79161234567"),
		Email:       ptr("masha@example.com"),
	}
	id := d.q.client.ID

	rec := testutil.Do(t, d.server(t), http.MethodPut, "/internal/dialogs/client", map[string]any{
		"clientId":    id.String(),
		"displayName": "  Мария  ",
		"language":    "en",
		"phone":       "",
	})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.ClientDto{
		Id:          id.String(),
		DisplayName: "Мария",
		Language:    "en",
		Created:     created,
	}, testutil.DecodeJSON[dialogsapi.ClientDto](t, rec))
	require.Equal(t, sqlc.UpdateClientParams{ID: id, DisplayName: "Мария", Language: ptr("en")}, *d.q.updatedClient)
}

func TestUpdateClientNotFound(t *testing.T) {
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodPut, "/internal/dialogs/client", map[string]any{
		"clientId":    uuid.NewString(),
		"displayName": "Маша",
	})

	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

func TestUpdateClientInvalid(t *testing.T) {
	id := uuid.NewString()
	for name, body := range map[string]any{
		"нет clientId":            map[string]any{"displayName": "Маша"},
		"clientId не uuid":        map[string]any{"clientId": "abc", "displayName": "Маша"},
		"нет displayName":         map[string]any{"clientId": id},
		"displayName из пробелов": map[string]any{"clientId": id, "displayName": "   "},
		"длинный displayName":     map[string]any{"clientId": id, "displayName": strings.Repeat("я", 256)},
		"длинный language":        map[string]any{"clientId": id, "displayName": "Маша", "language": strings.Repeat("r", 11)},
		"длинный phone":           map[string]any{"clientId": id, "displayName": "Маша", "phone": strings.Repeat("7", 51)},
		"длинный email":           map[string]any{"clientId": id, "displayName": "Маша", "email": strings.Repeat("m", 256)},
		"не JSON":                 "не JSON",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			rec := testutil.Do(t, d.server(t), http.MethodPut, "/internal/dialogs/client", body)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, d.q.calls)
		})
	}
}

func TestUpdateClientDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	rec := testutil.Do(t, d.server(t), http.MethodPut, "/internal/dialogs/client", map[string]any{
		"clientId":    uuid.NewString(),
		"displayName": "Маша",
	})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func getClient(t *testing.T, d *deps, clientID, serviceID string) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/client?id="+clientID+"&serviceId="+serviceID, nil)
	return rec.Code, rec.Body.String()
}

func TestGetClient(t *testing.T) {
	d := newDeps()
	d.q.serviceClient = &sqlc.GetServiceClientRow{
		ClientID:    uuid.New(),
		ServiceID:   uuid.New(),
		DisplayName: "Клиент",
		Language:    ptr("ru"),
		Blocked:     true,
		Created:     created,
	}
	sc := d.q.serviceClient

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/client?id="+sc.ClientID.String()+"&serviceId="+sc.ServiceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.ServiceClientDto{
		ClientId:    sc.ClientID.String(),
		ServiceId:   sc.ServiceID.String(),
		DisplayName: "Клиент",
		Language:    "ru",
		Blocked:     true,
		Created:     created,
	}, testutil.DecodeJSON[dialogsapi.ServiceClientDto](t, rec))
}

func TestGetClientNotFound(t *testing.T) {
	code, body := getClient(t, newDeps(), uuid.NewString(), uuid.NewString())

	require.Equal(t, http.StatusNotFound, code, body)
}

func TestGetClientInvalidID(t *testing.T) {
	for name, query := range map[string][2]string{
		"нет id":            {"", uuid.NewString()},
		"id не uuid":        {"abc", uuid.NewString()},
		"нет serviceId":     {uuid.NewString(), ""},
		"serviceId не uuid": {uuid.NewString(), "abc"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			code, body := getClient(t, d, query[0], query[1])

			require.Equal(t, http.StatusBadRequest, code, body)
			require.Zero(t, d.q.calls)
		})
	}
}

func TestGetClientDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	code, _ := getClient(t, d, uuid.NewString(), uuid.NewString())

	require.Equal(t, http.StatusInternalServerError, code)
}

func TestListClients(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()
	d.q.serviceClients = []sqlc.ListServiceClientsRow{
		{ClientID: uuid.New(), ServiceID: serviceID, DisplayName: "Маша", Blocked: true, Created: created},
	}
	row := d.q.serviceClients[0]

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/dialogs/client/list?serviceId="+serviceID.String()+"&blocked=true&restricted=false&page=2&size=5", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.ServiceClientPageDto{
		Items: []dialogsapi.ServiceClientDto{{
			ClientId:    row.ClientID.String(),
			ServiceId:   serviceID.String(),
			DisplayName: "Маша",
			Blocked:     true,
			Created:     created,
		}},
		Page:  2,
		Size:  5,
		Total: 1,
	}, testutil.DecodeJSON[dialogsapi.ServiceClientPageDto](t, rec))
	require.Equal(t, sqlc.ListServiceClientsParams{
		ServiceID:  serviceID,
		Blocked:    ptr(true),
		Restricted: ptr(false),
		Skip:       10,
		Size:       5,
	}, *d.q.listClients)
	require.Equal(t, sqlc.CountServiceClientsParams{
		ServiceID:  serviceID,
		Blocked:    ptr(true),
		Restricted: ptr(false),
	}, *d.q.countClients)
}

func TestListClientsDefaults(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/client/list?serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, dialogsapi.ServiceClientPageDto{Items: []dialogsapi.ServiceClientDto{}, Page: 0, Size: 20, Total: 0},
		testutil.DecodeJSON[dialogsapi.ServiceClientPageDto](t, rec))
	require.Equal(t, sqlc.ListServiceClientsParams{ServiceID: serviceID, Skip: 0, Size: 20}, *d.q.listClients)
}

func TestListClientsInvalid(t *testing.T) {
	serviceID := uuid.NewString()
	for name, query := range map[string]string{
		"нет serviceId":      "",
		"serviceId не uuid":  "serviceId=abc",
		"blocked не bool":    "serviceId=" + serviceID + "&blocked=yes",
		"restricted не bool": "serviceId=" + serviceID + "&restricted=1x",
		"page меньше 0":      "serviceId=" + serviceID + "&page=-1",
		"size 0":             "serviceId=" + serviceID + "&size=0",
		"size больше 100":    "serviceId=" + serviceID + "&size=101",
	} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()

			rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/client/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, d.q.calls)
		})
	}
}

func TestListClientsDBError(t *testing.T) {
	d := newDeps()
	d.q.err = errors.New("connection refused")

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/dialogs/client/list?serviceId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func postServiceClient(t *testing.T, d *deps, path string, body any) (int, string) {
	t.Helper()
	rec := testutil.Do(t, d.server(t), http.MethodPost, path, body)
	return rec.Code, rec.Body.String()
}

func withServiceClient(d *deps, blocked bool) map[string]any {
	d.q.serviceClient = &sqlc.GetServiceClientRow{
		ClientID:    uuid.New(),
		ServiceID:   uuid.New(),
		DisplayName: "Клиент",
		Blocked:     blocked,
		Created:     created,
	}
	return map[string]any{"clientId": d.q.serviceClient.ClientID, "serviceId": d.q.serviceClient.ServiceID}
}

func TestBlockClient(t *testing.T) {
	for name, blocked := range map[string]bool{"не заблокирован": false, "уже заблокирован": true} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			body := withServiceClient(d, blocked)

			rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client/block", body)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			got := testutil.DecodeJSON[dialogsapi.ServiceClientDto](t, rec)
			require.True(t, got.Blocked)
			require.Equal(t, d.q.serviceClient.ClientID.String(), got.ClientId)
		})
	}
}

func TestBlockClientNotFound(t *testing.T) {
	d := newDeps()
	withServiceClient(d, false)

	code, body := postServiceClient(t, d, "/api/dialogs/client/block",
		map[string]any{"clientId": uuid.NewString(), "serviceId": d.q.serviceClient.ServiceID})

	require.Equal(t, http.StatusUnprocessableEntity, code, body)
	require.False(t, d.q.serviceClient.Blocked)
}

func TestServiceClientRequestInvalid(t *testing.T) {
	for _, path := range []string{"/api/dialogs/client/block", "/api/dialogs/client/unblock"} {
		for name, body := range map[string]any{
			"нет clientId":      map[string]any{"serviceId": uuid.NewString()},
			"clientId не uuid":  map[string]any{"clientId": "abc", "serviceId": uuid.NewString()},
			"нет serviceId":     map[string]any{"clientId": uuid.NewString()},
			"serviceId не uuid": map[string]any{"clientId": uuid.NewString(), "serviceId": "abc"},
			"не JSON":           "не JSON",
		} {
			t.Run(path+" "+name, func(t *testing.T) {
				d := newDeps()

				code, resp := postServiceClient(t, d, path, body)

				require.Equal(t, http.StatusBadRequest, code, resp)
				require.Zero(t, d.q.calls)
			})
		}
	}
}

func TestBlockClientDBError(t *testing.T) {
	d := newDeps()
	body := withServiceClient(d, false)
	d.q.err = errors.New("connection refused")

	code, _ := postServiceClient(t, d, "/api/dialogs/client/block", body)

	require.Equal(t, http.StatusInternalServerError, code)
}

func TestUnblockClient(t *testing.T) {
	for name, blocked := range map[string]bool{"заблокирован": true, "уже разблокирован": false} {
		t.Run(name, func(t *testing.T) {
			d := newDeps()
			body := withServiceClient(d, blocked)

			rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/dialogs/client/unblock", body)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			got := testutil.DecodeJSON[dialogsapi.ServiceClientDto](t, rec)
			require.False(t, got.Blocked)
			require.Equal(t, d.q.serviceClient.ClientID.String(), got.ClientId)
		})
	}
}

func TestUnblockClientNotFound(t *testing.T) {
	d := newDeps()
	withServiceClient(d, true)

	code, body := postServiceClient(t, d, "/api/dialogs/client/unblock",
		map[string]any{"clientId": d.q.serviceClient.ClientID, "serviceId": uuid.NewString()})

	require.Equal(t, http.StatusUnprocessableEntity, code, body)
	require.True(t, d.q.serviceClient.Blocked)
}
