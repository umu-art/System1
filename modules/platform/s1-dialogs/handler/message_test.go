package handler_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	dialogsroutes "s1_dialogs_api/handlers"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-dialogs/handler"
	"system1/platform/s1-dialogs/service"
	"system1/platform/s1-dialogs/store/sqlc"
)

// fakeMessages подменяет базу: запоминает обновление ответа и сообщает, сколько строк оно задело.
type fakeMessages struct {
	sqlc.Querier
	rows  int64
	err   error
	got   *sqlc.SetMessageDeliveryParams
	calls int
}

func (f *fakeMessages) SetMessageDelivery(_ context.Context, arg sqlc.SetMessageDeliveryParams) (int64, error) {
	f.calls++
	f.got = &arg
	return f.rows, f.err
}

func setupMessage(q *fakeMessages) *echo.Echo {
	log := slog.New(slog.DiscardHandler)
	e := httpx.New(log)
	dialogsroutes.RouteMessageAPI(e, handler.NewMessage(service.NewMessage(nil, q, nil, log)))
	return e
}

func reportDelivery(t *testing.T, e *echo.Echo, body map[string]any) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodPost, "/api/dialogs/message/delivery", body).Code
}

func TestReportMessageDeliverySent(t *testing.T) {
	id := uuid.New()
	q := &fakeMessages{rows: 1}

	rec := testutil.Do(t, setupMessage(q), http.MethodPost, "/api/dialogs/message/delivery",
		map[string]any{"messageId": id.String(), "result": "sent", "externalId": "4522"})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, id, q.got.ID)
	require.Equal(t, "sent", *q.got.DeliveryStatus)
	require.Equal(t, "4522", *q.got.ExternalID)
}

func TestReportMessageDeliveryFailed(t *testing.T) {
	q := &fakeMessages{rows: 1}

	code := reportDelivery(t, setupMessage(q),
		map[string]any{"messageId": uuid.NewString(), "result": "failed", "externalId": "4522"})

	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "failed", *q.got.DeliveryStatus)
	require.Nil(t, q.got.ExternalID)
}

func TestReportMessageDeliveryNotFound(t *testing.T) {
	q := &fakeMessages{rows: 0}

	require.Equal(t, http.StatusNotFound, reportDelivery(t, setupMessage(q),
		map[string]any{"messageId": uuid.NewString(), "result": "sent"}))
}

func TestReportMessageDeliveryDatabaseError(t *testing.T) {
	q := &fakeMessages{err: errors.New("connection refused")}

	require.Equal(t, http.StatusInternalServerError, reportDelivery(t, setupMessage(q),
		map[string]any{"messageId": uuid.NewString(), "result": "sent"}))
}

func TestReportMessageDeliveryInvalid(t *testing.T) {
	for name, body := range map[string]map[string]any{
		"нет messageId":      {"result": "sent"},
		"messageId не uuid":  {"messageId": "abc", "result": "sent"},
		"нет result":         {"messageId": uuid.NewString()},
		"неизвестный result": {"messageId": uuid.NewString(), "result": "pending"},
		"externalId длиннее": {"messageId": uuid.NewString(), "result": "sent", "externalId": strings.Repeat("1", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeMessages{rows: 1}

			require.Equal(t, http.StatusBadRequest, reportDelivery(t, setupMessage(q), body))
			require.Zero(t, q.calls)
		})
	}
}
