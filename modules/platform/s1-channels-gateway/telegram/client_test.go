package telegram

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
)

const token = "123456789:secret-token"

func server(t *testing.T, status int, body string, check func(r *http.Request)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			check(r)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, testutil.DiscardLog())
}

func TestGetMe(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":{"id":42,"is_bot":true,"username":"test_bot"}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getMe", r.URL.Path)
	})

	bot, err := c.GetMe(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, Bot{ID: 42, Username: "test_bot"}, bot)
}

func TestGetMeInvalidToken(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{"ok": false, "error_code": status, "description": "Unauthorized"})
			c := server(t, status, string(body), nil)

			_, err := c.GetMe(t.Context(), token)

			ae, ok := apperr.As(err)
			require.True(t, ok)
			require.Equal(t, apperr.KindInvalid, ae.Kind)
		})
	}
}

func TestGetMeOtherError(t *testing.T) {
	c := server(t, http.StatusTooManyRequests, `{"ok":false,"error_code":429,"description":"Too Many Requests"}`, nil)

	_, err := c.GetMe(t.Context(), token)

	require.Error(t, err)
	_, ok := apperr.As(err)
	require.False(t, ok)
}

func TestDeleteWebhook(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":true}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/deleteWebhook", r.URL.Path)
		var params map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&params))
		require.Equal(t, map[string]any{"drop_pending_updates": false}, params)
	})

	require.NoError(t, c.DeleteWebhook(t.Context(), token))
}

func TestErrorWithoutToken(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c := New(srv.URL, testutil.DiscardLog())
	srv.Close()

	_, err := c.GetMe(t.Context(), token)

	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret-token")
}

func TestGetUpdates(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":[{"update_id":7},{"update_id":8}]}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getUpdates", r.URL.Path)
		var params map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&params))
		require.Equal(t, map[string]any{
			"offset":          float64(7),
			"timeout":         float64(pollSeconds),
			"allowed_updates": []any{"message", "my_chat_member"},
		}, params)
	})

	updates, err := c.GetUpdates(t.Context(), token, 7)

	require.NoError(t, err)
	require.Equal(t, []Update{{UpdateID: 7}, {UpdateID: 8}}, updates)
}

func TestGetUpdatesMessage(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":[{"update_id":9,"message":{"message_id":42,
		"from":{"id":100,"is_bot":false,"first_name":"Маша","last_name":"Иванова","language_code":"ru"},
		"chat":{"id":100,"type":"private"},"date":1764410400,"text":"Привет"}}]}`, nil)

	updates, err := c.GetUpdates(t.Context(), token, 0)

	require.NoError(t, err)
	require.Equal(t, []Update{{UpdateID: 9, Message: &Message{
		MessageID: 42,
		From:      &User{ID: 100, FirstName: "Маша", LastName: "Иванова", LanguageCode: "ru"},
		Chat:      Chat{ID: 100, Type: ChatPrivate},
		Date:      1764410400,
		Text:      "Привет",
	}}}, updates)
}

func TestGetUpdatesInvalidToken(t *testing.T) {
	c := server(t, http.StatusUnauthorized, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, nil)

	_, err := c.GetUpdates(t.Context(), token, 0)

	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindInvalid, ae.Kind)
}

func TestSendMessage(t *testing.T) {
	c := server(t, http.StatusOK, `{"ok":true,"result":{"message_id":4522,"chat":{"id":100,"type":"private"},"date":1764410400,"text":"Здравствуйте"}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/sendMessage", r.URL.Path)
		var params map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&params))
		require.Equal(t, map[string]any{"chat_id": float64(100), "text": "Здравствуйте"}, params)
	})

	id, err := c.SendMessage(t.Context(), token, 100, "Здравствуйте")

	require.NoError(t, err)
	require.Equal(t, int64(4522), id)
}

func TestSendMessageTooManyRequests(t *testing.T) {
	c := server(t, http.StatusTooManyRequests,
		`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}`, nil)

	_, err := c.SendMessage(t.Context(), token, 100, "Здравствуйте")

	var te *Error
	require.ErrorAs(t, err, &te)
	require.Equal(t, http.StatusTooManyRequests, te.Code)
	require.Equal(t, 3, te.RetryAfter)
}

func TestSendMessageBlocked(t *testing.T) {
	c := server(t, http.StatusForbidden, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, nil)

	_, err := c.SendMessage(t.Context(), token, 100, "Здравствуйте")

	var te *Error
	require.ErrorAs(t, err, &te)
	require.Equal(t, http.StatusForbidden, te.Code)
	require.NotContains(t, err.Error(), "secret-token")
}
