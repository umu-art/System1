package telegram

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/messenger"
)

func TestFetchUpdatesSplitsBatch(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":[{"update_id":7,"message":{"text":"a"}},{"update_id":9,"callback_query":{"id":"c"}}]}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getUpdates", r.URL.Path)
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.Equal(t, map[string]any{
			"offset":          float64(7),
			"timeout":         float64(25),
			"allowed_updates": []any{"message", "callback_query", "my_chat_member"},
		}, p)
	})

	got, err := a.FetchUpdates(t.Context(), token, "7", 25*time.Second)

	require.NoError(t, err)
	require.Equal(t, "10", got.Cursor)
	require.Len(t, got.Payloads, 2)
	require.JSONEq(t, `{"update_id":7,"message":{"text":"a"}}`, string(got.Payloads[0]))
	require.JSONEq(t, `{"update_id":9,"callback_query":{"id":"c"}}`, string(got.Payloads[1]))
}

func TestFetchUpdatesWithoutCursorSendsNoOffset(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":[]}`, func(r *http.Request) {
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.NotContains(t, p, "offset")
	})

	got, err := a.FetchUpdates(t.Context(), token, "", time.Second)

	require.NoError(t, err)
	require.Equal(t, messenger.Updates{Payloads: [][]byte{}, Cursor: ""}, got)
}

func TestFetchUpdatesEmptyBatchKeepsCursor(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":[]}`, nil)

	got, err := a.FetchUpdates(t.Context(), token, "42", time.Second)

	require.NoError(t, err)
	require.Equal(t, "42", got.Cursor)
	require.Empty(t, got.Payloads)
}

func TestFetchUpdatesKeepsUpdateWithoutID(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":[{"message":{}},{"update_id":3}]}`, nil)

	got, err := a.FetchUpdates(t.Context(), token, "1", time.Second)

	require.NoError(t, err)
	require.Equal(t, "4", got.Cursor)
	require.Len(t, got.Payloads, 2)
}

func TestFetchUpdatesError(t *testing.T) {
	a := server(t, http.StatusConflict, `{"ok":false,"error_code":409,"description":"Conflict: webhook is active"}`, nil)

	_, err := a.FetchUpdates(t.Context(), token, "", time.Second)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusConflict, pe.Status)
}
