package max

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/messenger"
)

func TestFetchUpdatesSplitsBatch(t *testing.T) {
	a := server(t, http.StatusOK, `{"updates":[{"update_type":"message_created","timestamp":1},{"update_type":"bot_started","timestamp":2}],"marker":77}`, func(r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/updates", r.URL.Path)
		q := r.URL.Query()
		require.Equal(t, "55", q.Get("marker"))
		require.Equal(t, "25", q.Get("timeout"))
		require.Equal(t, "100", q.Get("limit"))
		require.Equal(t, "message_created,bot_started,bot_stopped,message_callback", q.Get("types"))
	})

	got, err := a.FetchUpdates(t.Context(), token, "55", 25*time.Second)

	require.NoError(t, err)
	require.Equal(t, "77", got.Cursor)
	require.Len(t, got.Payloads, 2)
	require.JSONEq(t, `{"update_type":"message_created","timestamp":1}`, string(got.Payloads[0]))
	require.JSONEq(t, `{"update_type":"bot_started","timestamp":2}`, string(got.Payloads[1]))
}

func TestFetchUpdatesWithoutCursorSendsNoMarker(t *testing.T) {
	a := server(t, http.StatusOK, `{"updates":[],"marker":5}`, func(r *http.Request) {
		require.False(t, r.URL.Query().Has("marker"))
	})

	got, err := a.FetchUpdates(t.Context(), token, "", time.Second)

	require.NoError(t, err)
	require.Equal(t, messenger.Updates{Payloads: [][]byte{}, Cursor: "5"}, got)
}

func TestFetchUpdatesNullMarkerKeepsCursor(t *testing.T) {
	a := server(t, http.StatusOK, `{"updates":[],"marker":null}`, nil)

	got, err := a.FetchUpdates(t.Context(), token, "42", time.Second)

	require.NoError(t, err)
	require.Equal(t, "42", got.Cursor)
	require.Empty(t, got.Payloads)
}

func TestFetchUpdatesError(t *testing.T) {
	a := server(t, http.StatusUnauthorized, `{"code":"verify.token","message":"Invalid access_token"}`, nil)

	_, err := a.FetchUpdates(t.Context(), token, "", time.Second)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusUnauthorized, pe.Status)
}
