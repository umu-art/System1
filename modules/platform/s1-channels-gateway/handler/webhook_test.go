package handler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	gatewayroutes "s1_channels_gateway_api/handlers"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/messenger/telegram"
	"system1/platform/s1-channels-gateway/service"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

const (
	channelSecret = "channel-secret"
	secretHeader  = "X-Telegram-Bot-Api-Secret-Token"
	textUpdate    = `{"update_id":7,"message":{"message_id":1,"chat":{"id":42,"type":"private"},"from":{"id":42},"date":1,"text":"hi"}}`
)

type webhookDB struct {
	sqlc.Querier
	channelID uuid.UUID
	inserted  int64
	insertErr error
	inbox     []sqlc.CreateInboxParams
}

func (f *webhookDB) GetWebhookChannel(_ context.Context, id uuid.UUID) (sqlc.GetWebhookChannelRow, error) {
	if id != f.channelID {
		return sqlc.GetWebhookChannelRow{}, pgx.ErrNoRows
	}
	return sqlc.GetWebhookChannelRow{Platform: "telegram", Secret: channelSecret}, nil
}

func (f *webhookDB) CreateInbox(_ context.Context, arg sqlc.CreateInboxParams) (int64, error) {
	f.inbox = append(f.inbox, arg)
	return f.inserted, f.insertErr
}

func setupWebhook(db *webhookDB, wakes *int) *echo.Echo {
	log := testutil.DiscardLog()
	adapters := messenger.Adapters{"telegram": telegram.New(telegram.APIURL, log)}
	e := httpx.New(log)
	gatewayroutes.RouteWebhookAPI(e, handler.NewWebhook(service.NewWebhook(db, adapters, func() { *wakes++ }, log)))
	return e
}

func postUpdate(e *echo.Echo, channelID, secret, body string) int {
	req := httptest.NewRequest(http.MethodPost, "/api/channels-gateway/webhook?channelId="+channelID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(secretHeader, secret)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec.Code
}

func TestReceiveUpdate(t *testing.T) {
	channelID := uuid.New()
	tests := []struct {
		name      string
		channelID string
		secret    string
		body      string
		inserted  int64
		insertErr error
		status    int
		stored    bool
		woken     bool
	}{
		{name: "stored", secret: channelSecret, body: textUpdate, inserted: 1, status: http.StatusOK, stored: true, woken: true},
		{name: "duplicate", secret: channelSecret, body: textUpdate, status: http.StatusOK, stored: true},
		{name: "not needed", secret: channelSecret, body: `{"update_id":7,"edited_message":{}}`, status: http.StatusOK},
		{name: "invalid body", secret: channelSecret, body: `not json`, status: http.StatusBadRequest},
		{name: "invalid channel id", channelID: "abc", secret: channelSecret, body: textUpdate, status: http.StatusBadRequest},
		{name: "channel not found", channelID: uuid.NewString(), secret: channelSecret, body: textUpdate, status: http.StatusNotFound},
		{name: "wrong secret", secret: "other", body: `not json`, status: http.StatusUnauthorized},
		{name: "no secret", body: textUpdate, status: http.StatusUnauthorized},
		{name: "insert failed", secret: channelSecret, body: textUpdate, insertErr: errors.New("connection refused"), status: http.StatusInternalServerError, stored: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := &webhookDB{channelID: channelID, inserted: tt.inserted, insertErr: tt.insertErr}
			wakes := 0
			e := setupWebhook(db, &wakes)
			id := tt.channelID
			if id == "" {
				id = channelID.String()
			}

			status := postUpdate(e, id, tt.secret, tt.body)

			require.Equal(t, tt.status, status)
			require.Equal(t, tt.woken, wakes == 1)
			if !tt.stored {
				require.Empty(t, db.inbox)
				return
			}
			require.Equal(t, []sqlc.CreateInboxParams{{
				ChannelID:      channelID,
				ExternalChatID: "42",
				DedupKey:       "7",
				Payload:        []byte(textUpdate),
			}}, db.inbox)
		})
	}
}
