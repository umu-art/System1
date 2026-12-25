package telegram

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

func server(t *testing.T, status int, body string, check func(r *http.Request)) *Adapter {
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

func TestSecretFromHeader(t *testing.T) {
	h := http.Header{}
	h.Set("X-Telegram-Bot-Api-Secret-Token", "s")

	require.Equal(t, "s", New(APIURL, testutil.DiscardLog()).SecretFromHeader(h))
}

func TestGetBot(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":{"id":42,"is_bot":true,"username":"test_bot"}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getMe", r.URL.Path)
	})

	bot, err := a.GetBot(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, messenger.Bot{ExternalID: "42", Username: "test_bot"}, bot)
}

func TestGetBotInvalidToken(t *testing.T) {
	a := server(t, http.StatusUnauthorized, `{"ok":false,"error_code":401,"description":"Unauthorized"}`, nil)

	_, err := a.GetBot(t.Context(), token)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusUnauthorized, pe.Status)
	require.NotContains(t, err.Error(), token)
}

func TestErrorWithoutJSON(t *testing.T) {
	a := server(t, http.StatusBadGateway, `<html>bad gateway</html>`, nil)

	_, err := a.GetBot(t.Context(), token)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusBadGateway, pe.Status)
}

func TestErrorRetryAfter(t *testing.T) {
	a := server(t, http.StatusTooManyRequests, `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":7}}`, nil)

	_, err := a.GetBot(t.Context(), token)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusTooManyRequests, pe.Status)
	require.Equal(t, 7*time.Second, pe.RetryAfter)
}

func TestSetWebhook(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":true}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/setWebhook", r.URL.Path)
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.Equal(t, map[string]any{
			"url":             "https://example.com/hook",
			"secret_token":    "s",
			"allowed_updates": []any{"message", "callback_query", "my_chat_member"},
		}, p)
	})

	require.NoError(t, a.SetWebhook(t.Context(), token, "https://example.com/hook", "s"))
}

func TestAnswerCallback(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":true}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/answerCallbackQuery", r.URL.Path)
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.Equal(t, map[string]any{"callback_query_id": "cb-1"}, p)
	})

	require.NoError(t, a.AnswerCallback(t.Context(), token, "cb-1"))
}

func TestDeleteWebhook(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":true}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/deleteWebhook", r.URL.Path)
	})

	require.NoError(t, a.DeleteWebhook(t.Context(), token, "ignored"))
}

func TestDownloadURL(t *testing.T) {
	a := server(t, http.StatusOK, `{"ok":true,"result":{"file_path":"docs/a.pdf"}}`, func(r *http.Request) {
		require.Equal(t, "/bot"+token+"/getFile", r.URL.Path)
	})

	link, err := a.DownloadURL(t.Context(), token, "f")

	require.NoError(t, err)
	require.Equal(t, a.baseURL+"/file/bot"+token+"/docs/a.pdf", link)
}
