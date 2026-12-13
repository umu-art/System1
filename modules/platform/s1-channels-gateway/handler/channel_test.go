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
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/secret"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type fakeQueries struct {
	sqlc.Querier
	channel    *sqlc.GetChannelRow
	token      []byte
	secret     string
	list       []sqlc.ListChannelsRow
	total      int64
	err        error
	listParams *sqlc.ListChannelsParams
	countArgs  *sqlc.CountChannelsParams

	botConnected bool
	createErr    error
	created      *sqlc.CreateChannelParams
	createdID    uuid.UUID
	updateErr    error
	updated      *sqlc.UpdateChannelTokenParams
	dialogIDs    []uuid.UUID
	removedRows  int64
	removeErr    error
	removedID    *uuid.UUID

	serviceID          *uuid.UUID
	serviceChannelIDs  []uuid.UUID
	serviceChannelsErr error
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

func (f *fakeQueries) GetChannelBot(ctx context.Context, id uuid.UUID) (sqlc.GetChannelBotRow, error) {
	ch, err := f.GetChannel(ctx, id)
	if err != nil {
		return sqlc.GetChannelBotRow{}, err
	}
	return sqlc.GetChannelBotRow{Platform: ch.Platform, ExternalBotID: ch.ExternalBotID, Token: f.token, Secret: f.secret}, nil
}

func (f *fakeQueries) ListChannels(_ context.Context, arg sqlc.ListChannelsParams) ([]sqlc.ListChannelsRow, error) {
	f.listParams = &arg
	return f.list, f.err
}

func (f *fakeQueries) CountChannels(_ context.Context, arg sqlc.CountChannelsParams) (int64, error) {
	f.countArgs = &arg
	return f.total, f.err
}

func (f *fakeQueries) BotConnected(_ context.Context, _ sqlc.BotConnectedParams) (bool, error) {
	return f.botConnected, f.err
}

func (f *fakeQueries) CreateChannel(_ context.Context, arg sqlc.CreateChannelParams) (sqlc.CreateChannelRow, error) {
	if f.createErr != nil {
		return sqlc.CreateChannelRow{}, f.createErr
	}
	f.created = &arg
	f.createdID = uuid.New()
	return sqlc.CreateChannelRow{
		ID:            f.createdID,
		Created:       time.Now().UTC(),
		ServiceID:     arg.ServiceID,
		Platform:      arg.Platform,
		ExternalBotID: arg.ExternalBotID,
		BotUsername:   arg.BotUsername,
		Status:        "active",
	}, nil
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

func (f *fakeQueries) ListChannelDialogIDs(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.dialogIDs, nil
}

func (f *fakeQueries) ListServiceChannelIDs(_ context.Context, serviceID uuid.UUID) ([]uuid.UUID, error) {
	f.serviceID = &serviceID
	return f.serviceChannelIDs, f.serviceChannelsErr
}

func (f *fakeQueries) RemoveChannel(_ context.Context, id uuid.UUID) (int64, error) {
	if f.removeErr != nil {
		return 0, f.removeErr
	}
	f.removedID = &id
	return f.removedRows, nil
}

type fakeDialogs struct {
	service.Dialogs
	err     error
	batches [][]uuid.UUID
}

func (f *fakeDialogs) RemoveDialogs(_ context.Context, ids []uuid.UUID) error {
	f.batches = append(f.batches, ids)
	return f.err
}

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

type webhookCall struct {
	token, url, secret string
}

type fakeAdapter struct {
	messenger.Adapter
	bot          messenger.Bot
	getBotErr    error
	setErr       error
	deleteErr    error
	getBotTokens []string
	set          []webhookCall
	deleted      []webhookCall
}

func (f *fakeAdapter) GetBot(_ context.Context, token string) (messenger.Bot, error) {
	f.getBotTokens = append(f.getBotTokens, token)
	return f.bot, f.getBotErr
}

func (f *fakeAdapter) SetWebhook(_ context.Context, token, url, secret string) error {
	f.set = append(f.set, webhookCall{token: token, url: url, secret: secret})
	return f.setErr
}

func (f *fakeAdapter) DeleteWebhook(_ context.Context, token, url string) error {
	f.deleted = append(f.deleted, webhookCall{token: token, url: url})
	return f.deleteErr
}

const publicDomain = "stage.system1.pro"

func setup(q *fakeQueries) *echo.Echo {
	return setupWith(q, &fakeAdapter{}, nil)
}

func setupWith(q *fakeQueries, a *fakeAdapter, box *secret.Box) *echo.Echo {
	return setupFull(q, a, &fakeDialogs{}, &fakeOwners{}, box)
}

func setupFull(q *fakeQueries, a *fakeAdapter, dialogs *fakeDialogs, owners *fakeOwners, box *secret.Box) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	adapters := service.Adapters{"telegram": a}
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(service.NewChannel(q, adapters, dialogs, owners, box, publicDomain)))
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

func webhookURL(id uuid.UUID) string {
	return "https://" + publicDomain + "/api/channels-gateway/webhook?channelId=" + id.String()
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

var (
	testBot      = messenger.Bot{ExternalID: "42", Username: "test_bot"}
	invalidToken = &messenger.Error{Status: http.StatusUnauthorized, Message: "telegram getMe"}
	errPlatform  = errors.New("telegram: connection reset")
)

func TestCreateChannel(t *testing.T) {
	serviceID := uuid.New()
	q := &fakeQueries{}
	a := &fakeAdapter{bot: testBot}
	box := newBox(t)
	e := setupWith(q, a, box)
	body := createBody(serviceID)
	body["token"] = "  " + botToken + "  "

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", body)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret-token")
	got := testutil.DecodeJSON[gatewayapi.ChannelDto](t, rec)
	require.Equal(t, q.createdID.String(), got.Id)
	require.Equal(t, serviceID.String(), got.ServiceId)
	require.Equal(t, gatewayapi.CHANNELPLATFORM_TELEGRAM, got.Platform)
	require.Equal(t, "test_bot", got.BotUsername)
	require.Equal(t, gatewayapi.CHANNELSTATUS_ACTIVE, got.Status)

	require.Equal(t, []string{botToken}, a.getBotTokens)
	require.Equal(t, serviceID, q.created.ServiceID)
	require.Equal(t, "telegram", q.created.Platform)
	require.Equal(t, "42", q.created.ExternalBotID)
	require.Equal(t, "test_bot", q.created.BotUsername)
	plain, err := box.Decrypt(q.created.Token)
	require.NoError(t, err)
	require.Equal(t, botToken, plain)
	raw, err := base64.RawURLEncoding.DecodeString(q.created.Secret)
	require.NoError(t, err)
	require.Len(t, raw, 32)
	require.Equal(t, []webhookCall{{token: botToken, url: webhookURL(q.createdID), secret: q.created.Secret}}, a.set)
	require.Empty(t, a.deleted)
	require.Nil(t, q.removedID)
}

func TestCreateChannelSecretsDiffer(t *testing.T) {
	q := &fakeQueries{}
	e := setupWith(q, &fakeAdapter{bot: testBot}, newBox(t))

	require.Equal(t, http.StatusCreated, postChannel(t, e, createBody(uuid.New())))
	first := q.created.Secret
	require.Equal(t, http.StatusCreated, postChannel(t, e, createBody(uuid.New())))
	require.NotEqual(t, first, q.created.Secret)
}

func TestCreateChannelServiceNotFound(t *testing.T) {
	a := &fakeAdapter{}
	e := setupFull(&fakeQueries{}, a, &fakeDialogs{}, &fakeOwners{missing: true}, newBox(t))

	require.Equal(t, http.StatusNotFound, postChannel(t, e, createBody(uuid.New())))
	require.Empty(t, a.getBotTokens)
}

func TestCreateChannelOwnersError(t *testing.T) {
	a := &fakeAdapter{}
	e := setupFull(&fakeQueries{}, a, &fakeDialogs{}, &fakeOwners{err: errors.New("owners unavailable")}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "owners unavailable")
	require.Empty(t, a.getBotTokens)
}

func TestCreateChannelInvalidToken(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			q := &fakeQueries{}
			a := &fakeAdapter{getBotErr: &messenger.Error{Status: status, Message: "telegram getMe"}}
			e := setupWith(q, a, newBox(t))

			rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

			require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
			require.Contains(t, rec.Body.String(), "invalid token")
			require.Nil(t, q.created)
			require.Empty(t, a.set)
		})
	}
}

func TestCreateChannelGetBotError(t *testing.T) {
	q := &fakeQueries{}
	e := setupWith(q, &fakeAdapter{getBotErr: errPlatform}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection reset")
	require.Nil(t, q.created)
}

func TestCreateChannelBotConnected(t *testing.T) {
	q := &fakeQueries{botConnected: true}
	a := &fakeAdapter{bot: testBot}
	e := setupWith(q, a, newBox(t))

	require.Equal(t, http.StatusConflict, postChannel(t, e, createBody(uuid.New())))
	require.Nil(t, q.created)
	require.Empty(t, a.set)
}

func TestCreateChannelUniqueViolation(t *testing.T) {
	a := &fakeAdapter{bot: testBot}
	e := setupWith(&fakeQueries{createErr: &pgconn.PgError{Code: "23505"}}, a, newBox(t))

	require.Equal(t, http.StatusConflict, postChannel(t, e, createBody(uuid.New())))
	require.Empty(t, a.set)
}

func TestCreateChannelSetWebhookError(t *testing.T) {
	q := &fakeQueries{removedRows: 1}
	e := setupWith(q, &fakeAdapter{bot: testBot, setErr: errPlatform}, newBox(t))

	require.Equal(t, http.StatusBadGateway, postChannel(t, e, createBody(uuid.New())))
	require.NotNil(t, q.created)
	require.Equal(t, q.createdID, *q.removedID)
}

func TestCreateChannelSetWebhookAndRemoveError(t *testing.T) {
	q := &fakeQueries{removeErr: errors.New("connection refused")}
	e := setupWith(q, &fakeAdapter{bot: testBot, setErr: errPlatform}, newBox(t))

	rec := testutil.Do(t, e, http.MethodPost, "/api/channels-gateway/channel", createBody(uuid.New()))

	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")
}

func TestCreateChannelNoAdapter(t *testing.T) {
	for _, platform := range []string{"whatsapp", "vk", "max"} {
		t.Run(platform, func(t *testing.T) {
			a := &fakeAdapter{}
			e := setupWith(&fakeQueries{}, a, newBox(t))
			body := createBody(uuid.New())
			body["platform"] = platform

			require.Equal(t, http.StatusNotImplemented, postChannel(t, e, body))
			require.Empty(t, a.getBotTokens)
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
			a := &fakeAdapter{}
			e := setupWith(&fakeQueries{}, a, newBox(t))
			body := createBody(serviceID)
			change(body)

			require.Equal(t, http.StatusBadRequest, postChannel(t, e, body))
			require.Empty(t, a.getBotTokens)
		})
	}
}

const newToken = "123456:new-token"

func updateBody(id uuid.UUID) map[string]any {
	return map[string]any{"id": id, "token": newToken}
}

func putChannel(t *testing.T, e *echo.Echo, body any) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", body).Code
}

func storedChannel(t *testing.T, box *secret.Box) (sqlc.GetChannelRow, *fakeQueries) {
	t.Helper()
	row := channelRow(uuid.New())
	token, err := box.Encrypt(botToken)
	require.NoError(t, err)
	return row, &fakeQueries{channel: &row, token: token, secret: "channel-secret", removedRows: 1}
}

func TestUpdateChannel(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	a := &fakeAdapter{bot: messenger.Bot{ExternalID: "123456", Username: "renamed_bot"}}
	e := setupWith(q, a, box)
	body := updateBody(row.ID)
	body["token"] = " " + newToken + " "

	rec := testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", body)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "new-token")
	got := testutil.DecodeJSON[gatewayapi.ChannelDto](t, rec)
	require.Equal(t, row.ID.String(), got.Id)
	require.Equal(t, "renamed_bot", got.BotUsername)

	require.Equal(t, []string{newToken}, a.getBotTokens)
	require.Equal(t, []webhookCall{{token: newToken, url: webhookURL(row.ID), secret: "channel-secret"}}, a.set)
	require.Empty(t, a.deleted)
	require.Equal(t, row.ID, q.updated.ID)
	require.Equal(t, "renamed_bot", q.updated.BotUsername)
	plain, err := box.Decrypt(q.updated.Token)
	require.NoError(t, err)
	require.Equal(t, newToken, plain)
}

func TestUpdateChannelNotFound(t *testing.T) {
	a := &fakeAdapter{}
	e := setupWith(&fakeQueries{}, a, newBox(t))

	require.Equal(t, http.StatusNotFound, putChannel(t, e, updateBody(uuid.New())))
	require.Empty(t, a.getBotTokens)
}

func TestUpdateChannelInvalidToken(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	a := &fakeAdapter{getBotErr: invalidToken}
	e := setupWith(q, a, box)

	require.Equal(t, http.StatusUnprocessableEntity, putChannel(t, e, updateBody(row.ID)))
	require.Empty(t, a.set)
	require.Nil(t, q.updated)
}

func TestUpdateChannelAnotherBot(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	a := &fakeAdapter{bot: messenger.Bot{ExternalID: "999", Username: "other_bot"}}
	e := setupWith(q, a, box)

	rec := testutil.Do(t, e, http.MethodPut, "/api/channels-gateway/channel", updateBody(row.ID))

	require.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	require.Contains(t, rec.Body.String(), "token belongs to another bot")
	require.Empty(t, a.set)
	require.Nil(t, q.updated)
}

func TestUpdateChannelGetBotError(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	e := setupWith(q, &fakeAdapter{getBotErr: errPlatform}, box)

	require.Equal(t, http.StatusBadGateway, putChannel(t, e, updateBody(row.ID)))
	require.Nil(t, q.updated)
}

func TestUpdateChannelSetWebhookError(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	e := setupWith(q, &fakeAdapter{bot: messenger.Bot{ExternalID: "123456"}, setErr: errPlatform}, box)

	require.Equal(t, http.StatusBadGateway, putChannel(t, e, updateBody(row.ID)))
	require.Nil(t, q.updated)
}

func TestUpdateChannelRemovedMeanwhile(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.updateErr = pgx.ErrNoRows
	e := setupWith(q, &fakeAdapter{bot: messenger.Bot{ExternalID: "123456"}}, box)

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
			box := newBox(t)
			_, q := storedChannel(t, box)
			a := &fakeAdapter{}
			e := setupWith(q, a, box)
			body := updateBody(id)
			change(body)

			require.Equal(t, http.StatusBadRequest, putChannel(t, e, body))
			require.Empty(t, a.getBotTokens)
		})
	}
}

func deleteChannel(t *testing.T, e *echo.Echo, id string) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodDelete, "/api/channels-gateway/channel?id="+id, nil).Code
}

func TestDeleteChannel(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.dialogIDs = []uuid.UUID{uuid.New(), uuid.New()}
	dialogs := &fakeDialogs{}
	a := &fakeAdapter{}
	e := setupFull(q, a, dialogs, &fakeOwners{}, box)

	rec := testutil.Do(t, e, http.MethodDelete, "/api/channels-gateway/channel?id="+row.ID.String(), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, [][]uuid.UUID{q.dialogIDs}, dialogs.batches)
	require.Equal(t, []webhookCall{{token: botToken, url: webhookURL(row.ID)}}, a.deleted)
	require.Equal(t, row.ID, *q.removedID)
}

func TestDeleteChannelWithoutDialogs(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	dialogs := &fakeDialogs{}
	a := &fakeAdapter{}
	e := setupFull(q, a, dialogs, &fakeOwners{}, box)

	require.Equal(t, http.StatusNoContent, deleteChannel(t, e, row.ID.String()))
	require.Empty(t, dialogs.batches)
	require.Len(t, a.deleted, 1)
	require.NotNil(t, q.removedID)
}

func TestDeleteChannelDialogsInBatches(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.dialogIDs = make([]uuid.UUID, 2500)
	for i := range q.dialogIDs {
		q.dialogIDs[i] = uuid.New()
	}
	dialogs := &fakeDialogs{}
	e := setupFull(q, &fakeAdapter{}, dialogs, &fakeOwners{}, box)

	require.Equal(t, http.StatusNoContent, deleteChannel(t, e, row.ID.String()))
	require.Len(t, dialogs.batches, 3)
	require.Len(t, dialogs.batches[0], 1000)
	require.Len(t, dialogs.batches[1], 1000)
	require.Len(t, dialogs.batches[2], 500)
}

func TestDeleteChannelNotFound(t *testing.T) {
	dialogs := &fakeDialogs{}
	a := &fakeAdapter{}
	e := setupFull(&fakeQueries{}, a, dialogs, &fakeOwners{}, newBox(t))

	require.Equal(t, http.StatusNotFound, deleteChannel(t, e, uuid.NewString()))
	require.Empty(t, dialogs.batches)
	require.Empty(t, a.deleted)
}

func TestDeleteChannelDialogsError(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.dialogIDs = []uuid.UUID{uuid.New()}
	a := &fakeAdapter{}
	e := setupFull(q, a, &fakeDialogs{err: errors.New("remove dialogs: unexpected status 500")}, &fakeOwners{}, box)

	require.Equal(t, http.StatusInternalServerError, deleteChannel(t, e, row.ID.String()))
	require.Len(t, a.deleted, 1)
	require.Nil(t, q.removedID)
}

func TestDeleteChannelDeleteWebhookError(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	e := setupFull(q, &fakeAdapter{deleteErr: errPlatform}, &fakeDialogs{}, &fakeOwners{}, box)

	require.Equal(t, http.StatusBadGateway, deleteChannel(t, e, row.ID.String()))
	require.Nil(t, q.removedID)
}

func TestDeleteChannelTokenRevoked(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	e := setupFull(q, &fakeAdapter{deleteErr: invalidToken}, &fakeDialogs{}, &fakeOwners{}, box)

	require.Equal(t, http.StatusNoContent, deleteChannel(t, e, row.ID.String()))
	require.Equal(t, row.ID, *q.removedID)
}

func TestDeleteChannelRemovedMeanwhile(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.removedRows = 0
	e := setupFull(q, &fakeAdapter{}, &fakeDialogs{}, &fakeOwners{}, box)

	require.Equal(t, http.StatusNotFound, deleteChannel(t, e, row.ID.String()))
}

func TestDeleteChannelInvalidID(t *testing.T) {
	q := &fakeQueries{}
	e := setupFull(q, &fakeAdapter{}, &fakeDialogs{}, &fakeOwners{}, newBox(t))

	require.Equal(t, http.StatusBadRequest, deleteChannel(t, e, "abc"))
	require.Nil(t, q.removedID)
}

func deleteServiceChannels(t *testing.T, e *echo.Echo, serviceID string) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodDelete, "/api/channels-gateway/channel/by-service?serviceId="+serviceID, nil).Code
}

func TestDeleteServiceChannels(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.serviceChannelIDs = []uuid.UUID{row.ID}
	q.dialogIDs = []uuid.UUID{uuid.New()}
	dialogs := &fakeDialogs{}
	a := &fakeAdapter{}
	e := setupFull(q, a, dialogs, &fakeOwners{}, box)

	require.Equal(t, http.StatusNoContent, deleteServiceChannels(t, e, row.ServiceID.String()))
	require.Equal(t, row.ServiceID, *q.serviceID)
	require.Equal(t, []webhookCall{{token: botToken, url: webhookURL(row.ID)}}, a.deleted)
	require.Equal(t, [][]uuid.UUID{q.dialogIDs}, dialogs.batches)
	require.Equal(t, row.ID, *q.removedID)
}

func TestDeleteServiceChannelsNone(t *testing.T) {
	q := &fakeQueries{}
	a := &fakeAdapter{}
	e := setupFull(q, a, &fakeDialogs{}, &fakeOwners{}, newBox(t))

	require.Equal(t, http.StatusNoContent, deleteServiceChannels(t, e, uuid.NewString()))
	require.Empty(t, a.deleted)
	require.Nil(t, q.removedID)
}

func TestDeleteServiceChannelsRemovedMeanwhile(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.serviceChannelIDs = []uuid.UUID{uuid.New(), row.ID}
	a := &fakeAdapter{}
	e := setupFull(q, a, &fakeDialogs{}, &fakeOwners{}, box)

	require.Equal(t, http.StatusNoContent, deleteServiceChannels(t, e, row.ServiceID.String()))
	require.Len(t, a.deleted, 1)
	require.Equal(t, row.ID, *q.removedID)
}

func TestDeleteServiceChannelsDeleteWebhookError(t *testing.T) {
	box := newBox(t)
	row, q := storedChannel(t, box)
	q.serviceChannelIDs = []uuid.UUID{row.ID}
	e := setupFull(q, &fakeAdapter{deleteErr: errPlatform}, &fakeDialogs{}, &fakeOwners{}, box)

	require.Equal(t, http.StatusBadGateway, deleteServiceChannels(t, e, row.ServiceID.String()))
	require.Nil(t, q.removedID)
}

func TestDeleteServiceChannelsListError(t *testing.T) {
	q := &fakeQueries{serviceChannelsErr: errors.New("connection refused")}
	a := &fakeAdapter{}
	e := setupFull(q, a, &fakeDialogs{}, &fakeOwners{}, newBox(t))

	require.Equal(t, http.StatusInternalServerError, deleteServiceChannels(t, e, uuid.NewString()))
	require.Empty(t, a.deleted)
}

func TestDeleteServiceChannelsInvalidServiceID(t *testing.T) {
	for _, id := range []string{"", "abc"} {
		t.Run(id, func(t *testing.T) {
			q := &fakeQueries{}
			e := setupFull(q, &fakeAdapter{}, &fakeDialogs{}, &fakeOwners{}, newBox(t))

			require.Equal(t, http.StatusBadRequest, deleteServiceChannels(t, e, id))
			require.Nil(t, q.serviceID)
		})
	}
}
