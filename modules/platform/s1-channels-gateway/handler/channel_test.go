package handler_test

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	gatewayroutes "s1_channels_gateway_api/handlers"
	sharedaccess "system1/platform/internal/access"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/access"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/service"
)

type fakeAdapter struct {
	messenger.Adapter
	getBotTokens []string
}

func (f *fakeAdapter) GetBot(_ context.Context, token string) (messenger.Bot, error) {
	f.getBotTokens = append(f.getBotTokens, token)
	return messenger.Bot{}, nil
}

type allowAllAccess struct {
	accesssqlc.Querier
}

func (allowAllAccess) CanUserSeeService(context.Context, accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return true, nil
}

func setup(t *testing.T, a *fakeAdapter) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	adapters := messenger.Adapters{"telegram": a}
	ch, err := service.NewChannel(nil, adapters, nil, nil, service.ChannelConfig{
		PublicDomain: "stage.system1.pro",
		ReceiveModes: messenger.ReceiveModes{"telegram": messenger.ReceiveWebhook},
	})
	require.NoError(t, err)
	checker := access.NewChecker(sharedaccess.NewChecker(allowAllAccess{}), nil)
	gatewayroutes.RouteChannelAPI(e, handler.NewChannel(checker, ch))
	return e
}

func TestGetChannelInvalidID(t *testing.T) {
	for _, target := range []string{
		"/api/channels-gateway/channel",
		"/api/channels-gateway/channel?id=abc",
	} {
		t.Run(target, func(t *testing.T) {
			rec := testutil.Do(t, setup(t, &fakeAdapter{}), http.MethodGet, target, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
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
			rec := testutil.Do(t, setup(t, &fakeAdapter{}), http.MethodGet, "/api/channels-gateway/channel/list?"+query, nil)

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func createBody() map[string]any {
	return map[string]any{"serviceId": uuid.New(), "platform": "telegram", "token": "123456789:secret-token"}
}

func TestCreateChannelNoAdapter(t *testing.T) {
	for _, platform := range []string{"whatsapp", "vk", "max"} {
		t.Run(platform, func(t *testing.T) {
			a := &fakeAdapter{}
			body := createBody()
			body["platform"] = platform

			rec := testutil.Do(t, setup(t, a), http.MethodPost, "/api/channels-gateway/channel", body)

			require.Equal(t, http.StatusNotImplemented, rec.Code)
			require.Empty(t, a.getBotTokens)
		})
	}
}

func TestCreateChannelInvalidRequest(t *testing.T) {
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
			body := createBody()
			change(body)

			rec := testutil.Do(t, setup(t, a), http.MethodPost, "/api/channels-gateway/channel", body)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Empty(t, a.getBotTokens)
		})
	}
}

func TestUpdateChannelInvalidRequest(t *testing.T) {
	for name, change := range map[string]func(map[string]any){
		"no id":       func(b map[string]any) { delete(b, "id") },
		"bad id":      func(b map[string]any) { b["id"] = "abc" },
		"no token":    func(b map[string]any) { delete(b, "token") },
		"blank token": func(b map[string]any) { b["token"] = "  " },
		"long token":  func(b map[string]any) { b["token"] = strings.Repeat("a", 256) },
	} {
		t.Run(name, func(t *testing.T) {
			a := &fakeAdapter{}
			body := map[string]any{"id": uuid.New(), "token": "123456:new-token"}
			change(body)

			rec := testutil.Do(t, setup(t, a), http.MethodPut, "/api/channels-gateway/channel", body)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Empty(t, a.getBotTokens)
		})
	}
}

func TestDeleteChannelInvalidID(t *testing.T) {
	rec := testutil.Do(t, setup(t, &fakeAdapter{}), http.MethodDelete, "/api/channels-gateway/channel?id=abc", nil)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}
