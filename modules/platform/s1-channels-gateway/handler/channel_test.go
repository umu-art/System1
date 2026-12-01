package handler_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	gatewayroutes "s1_channels_gateway_api/handlers"
	gatewayapi "s1_channels_gateway_api/models"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/telegram"
)

// fakeQueries подменяет базу: возвращает заданные строки и запоминает параметры запросов.
type fakeQueries struct {
	sqlc.Querier
	channel    *sqlc.GetChannelRow
	list       []sqlc.ListChannelsRow
	total      int64
	err        error
	listParams *sqlc.ListChannelsParams
	countArgs  *sqlc.CountChannelsParams

	botConnected bool
	createErr    error
	created      *sqlc.CreateChannelParams
	updateErr    error
	updated      *sqlc.UpdateChannelTokenParams
	dialogIDs    []uuid.UUID
	removedRows  int64
	removeErr    error
	removedID    *uuid.UUID
}

func (f *fakeQueries) ListChannelDialogIDs(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.dialogIDs, nil
}

func (f *fakeQueries) RemoveChannel(_ context.Context, id uuid.UUID) (int64, error) {
	if f.removeErr != nil {
		return 0, f.removeErr
	}
	f.removedID = &id
	return f.removedRows, nil
}

// fakeDialogs подменяет сервис диалогов и запоминает пачки удаляемых диалогов.
type fakeDialogs struct {
	service.Dialogs
	err     error
	batches [][]uuid.UUID
}

func (f *fakeDialogs) RemoveDialogs(_ context.Context, ids []uuid.UUID) error {
	f.batches = append(f.batches, ids)
	return f.err
}

// fakeOwners подменяет сервис владельцев: сервис есть, пока не задано missing или err.
type fakeOwners struct {
	missing bool
	err     error
}

func (f *fakeOwners) GetService(_ context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	if f.err != nil {
		return ownersapi.ServiceDto{}, f.err
	}
	if f.missing {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	return ownersapi.ServiceDto{Id: id.String()}, nil
}

func (f *fakeQueries) UpdateChannelToken(_ context.Context, arg sqlc.UpdateChannelTokenParams) (sqlc.UpdateChannelTokenRow, error) {
	if f.updateErr != nil {
		return sqlc.UpdateChannelTokenRow{}, f.updateErr
	}
	f.updated = &arg
	row := sqlc.UpdateChannelTokenRow(*f.channel)
	row.BotUsername = arg.BotUsername
	now := time.Now().UTC()
	row.Updated = &now
	return row, nil
}

func (f *fakeQueries) BotConnected(_ context.Context, _ sqlc.BotConnectedParams) (bool, error) {
	return f.botConnected, f.err
}

func (f *fakeQueries) CreateChannel(_ context.Context, arg sqlc.CreateChannelParams) (sqlc.CreateChannelRow, error) {
	if f.createErr != nil {
		return sqlc.CreateChannelRow{}, f.createErr
	}
	f.created = &arg
	return sqlc.CreateChannelRow{
		ID:            uuid.New(),
		Created:       time.Now().UTC(),
		ServiceID:     arg.ServiceID,
		Platform:      arg.Platform,
		ExternalBotID: arg.ExternalBotID,
		BotUsername:   arg.BotUsername,
		Status:        "active",
	}, nil
}

// fakeTelegram подменяет Bot API и считает вызовы.
type fakeTelegram struct {
	bot              telegram.Bot
	getMeErr         error
	deleteWebhookErr error
	getMeCalls       int
	deleteCalls      int
	token            string
}

func (f *fakeTelegram) GetMe(_ context.Context, token string) (telegram.Bot, error) {
	f.getMeCalls++
	f.token = token
	return f.bot, f.getMeErr
}

func (f *fakeTelegram) DeleteWebhook(_ context.Context, _ string) error {
	f.deleteCalls++
	return f.deleteWebhookErr
}

func (f *fakeTelegram) GetUpdates(_ context.Context, _ string, _ int64) ([]telegram.Update, error) {
	return nil, nil
}

func (f *fakeTelegram) SendMessage(_ context.Context, _ string, _ int64, _ string) (int64, error) {
	return 0, nil
}

func (f *fakeQueries) GetChannel(_ context.Context, id uuid.UUID) (sqlc.GetChannelRow, error) {
	if f.err != nil {
		return sqlc.GetChannelRow{}, f.err
	}
	if f.channel == nil || f.channel.ID != id {
		return sqlc.GetChannelRow{}, pgx.ErrNoRows
	}
	return *f.channel, nil
}

func (f *fakeQueries) ListChannels(_ context.Context, arg sqlc.ListChannelsParams) ([]sqlc.ListChannelsRow, error) {
	f.listParams = &arg
	return f.list, f.err
}

func (f *fakeQueries) CountChannels(_ context.Context, arg sqlc.CountChannelsParams) (int64, error) {
	f.countArgs = &arg
	return f.total, f.err
}

func setup(q *fakeQueries) *echo.Echo {
	return setupWith(q, &fakeTelegram{}, nil)
}

func setupWith(q *fakeQueries, tg *fakeTelegram, box *secret.Box) *echo.Echo {
	return setupFull(q, tg, &fakeDialogs{}, &fakeOwners{}, box)
}

func setupFull(q *fakeQueries, tg *fakeTelegram, dialogs *fakeDialogs, owners *fakeOwners, box *secret.Box) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(service.NewChannel(q, tg, dialogs, owners, box)))
	return e
}

func newBox(t *testing.T) *secret.Box {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	box, err := secret.New(base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	return box
}

const botToken = "123456789:secret-token"

func createBody(serviceID uuid.UUID) map[string]any {
	return map[string]any{"serviceId": serviceID, "platform": "telegram", "token": botToken}
}

func postChannel(t *testing.T, e *echo.Echo, body any) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", body).Code
}

func channelRow(serviceID uuid.UUID) sqlc.GetChannelRow {
	return sqlc.GetChannelRow{
		ID:            uuid.New(),
		Created:       time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
		ServiceID:     serviceID,
		Platform:      "telegram",
		ExternalBotID: "123456",
		BotUsername:   "test_bot",
		Status:        "active",
	}
}

func TestGetChannel(t *testing.T) {
	row := channelRow(uuid.New())
	e := setup(&fakeQueries{channel: &row})

	rec := testutil.Do(t, e, http.MethodGet, "/api/channels-gateway/channel?id="+row.ID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, gatewayapi.ChannelDto{
		Id:          row.ID.String(),
		ServiceId:   row.ServiceID.String(),
		Platform:    gatewayapi.CHANNELPLATFORM_TELEGRAM,
		BotUsername: "test_bot",
		Status:      gatewayapi.CHANNELSTATUS_ACTIVE,
		Created:     row.Created,
	}, testutil.DecodeJSON[gatewayapi.ChannelDto](t, rec))
	require.NotContains(t, rec.Body.String(), "token")
}

func TestGetChannelNotFound(t *testing.T) {
	e := setup(&fakeQueries{})

	rec := testutil.Do(t, e, http.MethodGet, "/api/channels-gateway/channel?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestGetChannelInvalidID(t *testing.T) {
	for _, target := range []string{
		"/api/channels-gateway/channel",
		"/api/channels-gateway/channel?id=abc",
	} {
		t.Run(target, func(t *testing.T) {
			e := setup(&fakeQueries{})

			rec := testutil.Do(t, e, http.MethodGet, target, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestGetChannelDBError(t *testing.T) {
	e := setup(&fakeQueries{err: errors.New("connection refused")})

	rec := testutil.Do(t, e, http.MethodGet, "/api/channels-gateway/channel?id="+uuid.NewString(), nil)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestListChannels(t *testing.T) {
	serviceID := uuid.New()
	first, second := channelRow(serviceID), channelRow(serviceID)
	q := &fakeQueries{
		list:  []sqlc.ListChannelsRow{sqlc.ListChannelsRow(first), sqlc.ListChannelsRow(second)},
		total: 7,
	}
	e := setup(q)

	rec := testutil.Do(t, e, http.MethodGet,
		"/api/channels-gateway/channel/list?serviceId="+serviceID.String()+"&status=active&page=2&size=3", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[gatewayapi.ChannelPageDto](t, rec)
	require.Len(t, got.Items, 2)
	require.Equal(t, first.ID.String(), got.Items[0].Id)
	require.Equal(t, second.ID.String(), got.Items[1].Id)
	require.Equal(t, int32(2), got.Page)
	require.Equal(t, int32(3), got.Size)
	require.Equal(t, int32(7), got.Total)

	active := "active"
	require.Equal(t, sqlc.ListChannelsParams{ServiceID: serviceID, Status: &active, Skip: 6, Size: 3}, *q.listParams)
	require.Equal(t, sqlc.CountChannelsParams{ServiceID: serviceID, Status: &active}, *q.countArgs)
}

func TestListChannelsDefaults(t *testing.T) {
	serviceID := uuid.New()
	q := &fakeQueries{}
	e := setup(q)

	rec := testutil.Do(t, e, http.MethodGet, "/api/channels-gateway/channel/list?serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.JSONEq(t, `{"items":[],"page":0,"size":20,"total":0}`, rec.Body.String())
	require.Equal(t, sqlc.ListChannelsParams{ServiceID: serviceID, Skip: 0, Size: 20}, *q.listParams)
}

func TestListChannelsInvalidParams(t *testing.T) {
	serviceID := uuid.NewString()
	for _, query := range []string{
		"",
		"serviceId=abc",
		"serviceId=" + serviceID + "&status=removed",
		"serviceId=" + serviceID + "&page=-1",
		"serviceId=" + serviceID + "&page=x",
		"serviceId=" + serviceID + "&size=0",
		"serviceId=" + serviceID + "&size=101",
	} {
		t.Run(query, func(t *testing.T) {
			e := setup(&fakeQueries{})

			rec := testutil.Do(t, e, http.MethodGet, "/api/channels-gateway/channel/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestCreateChannel(t *testing.T) {
	serviceID := uuid.New()
	q := &fakeQueries{}
	tg := &fakeTelegram{bot: telegram.Bot{ID: 42, Username: "test_bot"}}
	box := newBox(t)
	e := setupWith(q, tg, box)
	body := createBody(serviceID)
	body["token"] = "  " + botToken + "  "

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", body)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret-token")
	got := testutil.DecodeJSON[gatewayapi.ChannelDto](t, rec)
	require.Equal(t, serviceID.String(), got.ServiceId)
	require.Equal(t, gatewayapi.CHANNELPLATFORM_TELEGRAM, got.Platform)
	require.Equal(t, "test_bot", got.BotUsername)
	require.Equal(t, gatewayapi.CHANNELSTATUS_ACTIVE, got.Status)

	require.Equal(t, botToken, tg.token)
	require.Equal(t, 1, tg.deleteCalls)
	require.Equal(t, serviceID, q.created.ServiceID)
	require.Equal(t, "telegram", q.created.Platform)
	require.Equal(t, "42", q.created.ExternalBotID)
	require.Equal(t, "test_bot", q.created.BotUsername)
	require.NotContains(t, string(q.created.Token), "secret-token")
	plain, err := box.Decrypt(q.created.Token)
	require.NoError(t, err)
	require.Equal(t, botToken, plain)
}

func TestCreateChannelServiceNotFound(t *testing.T) {
	tg := &fakeTelegram{}
	e := setupFull(&fakeQueries{}, tg, &fakeDialogs{}, &fakeOwners{missing: true}, newBox(t))

	require.Equal(t, http.StatusNotFound, postChannel(t, e, createBody(uuid.New())))
	require.Zero(t, tg.getMeCalls)
}

func TestCreateChannelOwnersError(t *testing.T) {
	tg := &fakeTelegram{}
	e := setupFull(&fakeQueries{}, tg, &fakeDialogs{}, &fakeOwners{err: errors.New("owners unavailable")}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "owners unavailable")
	require.Zero(t, tg.getMeCalls)
}

func TestCreateChannelInvalidToken(t *testing.T) {
	q := &fakeQueries{}
	tg := &fakeTelegram{getMeErr: apperr.Invalid("invalid token")}
	e := setupWith(q, tg, newBox(t))

	require.Equal(t, http.StatusBadRequest, postChannel(t, e, createBody(uuid.New())))
	require.Zero(t, tg.deleteCalls)
	require.Nil(t, q.created)
}

func TestCreateChannelBotConnected(t *testing.T) {
	q := &fakeQueries{botConnected: true}
	tg := &fakeTelegram{bot: telegram.Bot{ID: 42, Username: "test_bot"}}
	e := setupWith(q, tg, newBox(t))

	require.Equal(t, http.StatusConflict, postChannel(t, e, createBody(uuid.New())))
	require.Zero(t, tg.deleteCalls)
	require.Nil(t, q.created)
}

func TestCreateChannelUniqueViolation(t *testing.T) {
	q := &fakeQueries{createErr: &pgconn.PgError{Code: "23505"}}
	e := setupWith(q, &fakeTelegram{bot: telegram.Bot{ID: 42}}, newBox(t))

	require.Equal(t, http.StatusConflict, postChannel(t, e, createBody(uuid.New())))
}

func TestCreateChannelTelegramError(t *testing.T) {
	q := &fakeQueries{}
	e := setupWith(q, &fakeTelegram{getMeErr: errors.New("telegram getMe: timeout")}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Nil(t, q.created)
}

func TestCreateChannelDeleteWebhookError(t *testing.T) {
	q := &fakeQueries{}
	tg := &fakeTelegram{bot: telegram.Bot{ID: 42}, deleteWebhookErr: errors.New("telegram deleteWebhook: timeout")}
	e := setupWith(q, tg, newBox(t))

	require.Equal(t, http.StatusInternalServerError, postChannel(t, e, createBody(uuid.New())))
	require.Nil(t, q.created)
}

func TestCreateChannelNotTelegram(t *testing.T) {
	for _, platform := range []string{"whatsapp", "vk", "max"} {
		t.Run(platform, func(t *testing.T) {
			tg := &fakeTelegram{}
			e := setupWith(&fakeQueries{}, tg, newBox(t))
			body := createBody(uuid.New())
			body["platform"] = platform

			require.Equal(t, http.StatusNotImplemented, postChannel(t, e, body))
			require.Zero(t, tg.getMeCalls)
		})
	}
}

func TestCreateChannelInvalidRequest(t *testing.T) {
	serviceID := uuid.New()
	for name, change := range map[string]func(map[string]any){
		"no serviceId":   func(b map[string]any) { delete(b, "serviceId") },
		"bad serviceId":  func(b map[string]any) { b["serviceId"] = "abc" },
		"no platform":    func(b map[string]any) { delete(b, "platform") },
		"bad platform":   func(b map[string]any) { b["platform"] = "icq" },
		"no token":       func(b map[string]any) { delete(b, "token") },
		"blank token":    func(b map[string]any) { b["token"] = "   " },
		"long token":     func(b map[string]any) { b["token"] = strings.Repeat("a", 256) },
		"token not text": func(b map[string]any) { b["token"] = 123 },
	} {
		t.Run(name, func(t *testing.T) {
			tg := &fakeTelegram{}
			e := setupWith(&fakeQueries{}, tg, newBox(t))
			body := createBody(serviceID)
			change(body)

			require.Equal(t, http.StatusBadRequest, postChannel(t, e, body))
			require.Zero(t, tg.getMeCalls)
		})
	}
}

func updateBody(id uuid.UUID) map[string]any {
	return map[string]any{"id": id, "token": botToken}
}

func putChannel(t *testing.T, e *echo.Echo, body any) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", body).Code
}

func TestUpdateChannel(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row}
	tg := &fakeTelegram{bot: telegram.Bot{ID: 123456, Username: "renamed_bot"}}
	box := newBox(t)
	e := setupWith(q, tg, box)
	body := updateBody(row.ID)
	body["token"] = " " + botToken + " "

	rec := testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", body)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret-token")
	got := testutil.DecodeJSON[gatewayapi.ChannelDto](t, rec)
	require.Equal(t, row.ID.String(), got.Id)
	require.Equal(t, "renamed_bot", got.BotUsername)

	require.Equal(t, botToken, tg.token)
	require.Zero(t, tg.deleteCalls)
	require.Equal(t, row.ID, q.updated.ID)
	require.Equal(t, "renamed_bot", q.updated.BotUsername)
	plain, err := box.Decrypt(q.updated.Token)
	require.NoError(t, err)
	require.Equal(t, botToken, plain)
}

func TestUpdateChannelNotFound(t *testing.T) {
	tg := &fakeTelegram{}
	e := setupWith(&fakeQueries{}, tg, newBox(t))

	require.Equal(t, http.StatusNotFound, putChannel(t, e, updateBody(uuid.New())))
	require.Zero(t, tg.getMeCalls)
}

func TestUpdateChannelInvalidToken(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row}
	e := setupWith(q, &fakeTelegram{getMeErr: apperr.Invalid("invalid token")}, newBox(t))

	require.Equal(t, http.StatusBadRequest, putChannel(t, e, updateBody(row.ID)))
	require.Nil(t, q.updated)
}

func TestUpdateChannelAnotherBot(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row}
	e := setupWith(q, &fakeTelegram{bot: telegram.Bot{ID: 999, Username: "other_bot"}}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", updateBody(row.ID))

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "token belongs to another bot")
	require.Nil(t, q.updated)
}

func TestUpdateChannelTelegramError(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row}
	e := setupWith(q, &fakeTelegram{getMeErr: errors.New("telegram getMe: timeout")}, newBox(t))

	require.Equal(t, http.StatusInternalServerError, putChannel(t, e, updateBody(row.ID)))
	require.Nil(t, q.updated)
}

func TestUpdateChannelRemovedMeanwhile(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row, updateErr: pgx.ErrNoRows}
	e := setupWith(q, &fakeTelegram{bot: telegram.Bot{ID: 123456}}, newBox(t))

	require.Equal(t, http.StatusNotFound, putChannel(t, e, updateBody(row.ID)))
}

func TestUpdateChannelInvalidRequest(t *testing.T) {
	id := uuid.New()
	for name, change := range map[string]func(map[string]any){
		"no id":       func(b map[string]any) { delete(b, "id") },
		"bad id":      func(b map[string]any) { b["id"] = "abc" },
		"no token":    func(b map[string]any) { delete(b, "token") },
		"blank token": func(b map[string]any) { b["token"] = "  " },
		"long token":  func(b map[string]any) { b["token"] = strings.Repeat("a", 256) },
	} {
		t.Run(name, func(t *testing.T) {
			row := channelRow(uuid.New())
			tg := &fakeTelegram{}
			e := setupWith(&fakeQueries{channel: &row}, tg, newBox(t))
			body := updateBody(id)
			change(body)

			require.Equal(t, http.StatusBadRequest, putChannel(t, e, body))
			require.Zero(t, tg.getMeCalls)
		})
	}
}

func deleteChannel(t *testing.T, e *echo.Echo, id string) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodDelete, "/api/channels-gateway/channel?id="+id, nil).Code
}

func TestDeleteChannel(t *testing.T) {
	row := channelRow(uuid.New())
	dialogIDs := []uuid.UUID{uuid.New(), uuid.New()}
	q := &fakeQueries{channel: &row, dialogIDs: dialogIDs, removedRows: 1}
	dialogs := &fakeDialogs{}
	e := setupFull(q, &fakeTelegram{}, dialogs, &fakeOwners{}, nil)

	rec := testutil.Do(t, e, http.MethodDelete, "/api/channels-gateway/channel?id="+row.ID.String(), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, [][]uuid.UUID{dialogIDs}, dialogs.batches)
	require.Equal(t, row.ID, *q.removedID)
}

func TestDeleteChannelWithoutDialogs(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row, removedRows: 1}
	dialogs := &fakeDialogs{}
	e := setupFull(q, &fakeTelegram{}, dialogs, &fakeOwners{}, nil)

	require.Equal(t, http.StatusNoContent, deleteChannel(t, e, row.ID.String()))
	require.Empty(t, dialogs.batches)
	require.NotNil(t, q.removedID)
}

func TestDeleteChannelDialogsInBatches(t *testing.T) {
	row := channelRow(uuid.New())
	ids := make([]uuid.UUID, 2500)
	for i := range ids {
		ids[i] = uuid.New()
	}
	q := &fakeQueries{channel: &row, dialogIDs: ids, removedRows: 1}
	dialogs := &fakeDialogs{}
	e := setupFull(q, &fakeTelegram{}, dialogs, &fakeOwners{}, nil)

	require.Equal(t, http.StatusNoContent, deleteChannel(t, e, row.ID.String()))
	require.Len(t, dialogs.batches, 3)
	require.Len(t, dialogs.batches[0], 1000)
	require.Len(t, dialogs.batches[1], 1000)
	require.Len(t, dialogs.batches[2], 500)
}

func TestDeleteChannelNotFound(t *testing.T) {
	dialogs := &fakeDialogs{}
	e := setupFull(&fakeQueries{}, &fakeTelegram{}, dialogs, &fakeOwners{}, nil)

	require.Equal(t, http.StatusNotFound, deleteChannel(t, e, uuid.NewString()))
	require.Empty(t, dialogs.batches)
}

func TestDeleteChannelDialogsError(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row, dialogIDs: []uuid.UUID{uuid.New()}, removedRows: 1}
	e := setupFull(q, &fakeTelegram{}, &fakeDialogs{err: errors.New("remove dialogs: unexpected status 503")}, &fakeOwners{}, nil)

	require.Equal(t, http.StatusInternalServerError, deleteChannel(t, e, row.ID.String()))
	require.Nil(t, q.removedID)
}

func TestDeleteChannelRemovedMeanwhile(t *testing.T) {
	row := channelRow(uuid.New())
	q := &fakeQueries{channel: &row, removedRows: 0}
	e := setupFull(q, &fakeTelegram{}, &fakeDialogs{}, &fakeOwners{}, nil)

	require.Equal(t, http.StatusNotFound, deleteChannel(t, e, row.ID.String()))
}

func TestDeleteChannelInvalidID(t *testing.T) {
	q := &fakeQueries{}
	e := setupFull(q, &fakeTelegram{}, &fakeDialogs{}, &fakeOwners{}, nil)

	require.Equal(t, http.StatusBadRequest, deleteChannel(t, e, "abc"))
	require.Nil(t, q.removedID)
}
