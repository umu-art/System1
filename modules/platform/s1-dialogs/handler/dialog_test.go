package handler_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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

// fakeQueries подменяет базу: запоминает параметры запросов и возвращает заданную ошибку.
type fakeQueries struct {
	sqlc.Querier
	err     error
	removed []uuid.UUID
	calls   int
}

func (f *fakeQueries) RemoveDialogs(_ context.Context, ids []uuid.UUID) error {
	f.calls++
	f.removed = ids
	return f.err
}

func setupDialog(q *fakeQueries) *echo.Echo {
	e := httpx.New(slog.New(slog.DiscardHandler))
	dialogsroutes.RouteDialogAPI(e, handler.NewDialog(service.NewDialog(nil, q, nil)))
	return e
}

func removeDialogs(t *testing.T, e *echo.Echo, ids any) int {
	t.Helper()
	return testutil.Do(t, e, http.MethodPost, "/api/dialogs/dialog/remove-batch", map[string]any{"dialogIds": ids}).Code
}

func TestRemoveDialogs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	q := &fakeQueries{}
	e := setupDialog(q)

	rec := testutil.Do(t, e, http.MethodPost, "/api/dialogs/dialog/remove-batch",
		map[string]any{"dialogIds": []string{a.String(), b.String()}})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, rec.Body.String())
	require.Equal(t, []uuid.UUID{a, b}, q.removed)
}

func TestRemoveDialogsMaxBatch(t *testing.T) {
	ids := make([]string, 1000)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	q := &fakeQueries{}

	require.Equal(t, http.StatusOK, removeDialogs(t, setupDialog(q), ids))
	require.Len(t, q.removed, 1000)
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
			q := &fakeQueries{}

			require.Equal(t, http.StatusBadRequest, removeDialogs(t, setupDialog(q), ids))
			require.Zero(t, q.calls)
		})
	}
}

func TestRemoveDialogsDBError(t *testing.T) {
	q := &fakeQueries{err: errors.New("connection refused")}

	require.Equal(t, http.StatusInternalServerError, removeDialogs(t, setupDialog(q), []string{uuid.NewString()}))
}
