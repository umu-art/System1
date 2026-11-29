package handler_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	gatewayroutes "s1_channels_gateway_api/handlers"
	gatewayapi "s1_channels_gateway_api/models"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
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
	e := httpx.New(slog.New(slog.DiscardHandler))
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(service.NewChannel(q)))
	return e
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
