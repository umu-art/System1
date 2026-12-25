package max

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"system1/platform/internal/testutil"
	"system1/platform/s1-channels-gateway/messenger"
)

const token = "max-secret-token"

func server(t *testing.T, status int, body string, check func(r *http.Request)) *Adapter {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, token, r.Header.Get("Authorization"))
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
	h.Set("X-Max-Bot-Api-Secret", "s")

	require.Equal(t, "s", New(APIURL, testutil.DiscardLog()).SecretFromHeader(h))
}

func TestGetBot(t *testing.T) {
	a := server(t, http.StatusOK, `{"user_id":42,"first_name":"Bot","username":"test_bot","is_bot":true}`, func(r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/me", r.URL.Path)
	})

	bot, err := a.GetBot(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, messenger.Bot{ExternalID: "42", Username: "test_bot"}, bot)
}

func TestGetBotInvalidToken(t *testing.T) {
	a := server(t, http.StatusUnauthorized, `{"code":"verify.token","message":"Invalid access_token"}`, nil)

	_, err := a.GetBot(t.Context(), token)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusUnauthorized, pe.Status)
	require.NotContains(t, err.Error(), token)
}

func TestErrorWithoutJSON(t *testing.T) {
	a := server(t, http.StatusServiceUnavailable, ``, nil)

	_, err := a.GetBot(t.Context(), token)

	var pe *messenger.Error
	require.ErrorAs(t, err, &pe)
	require.Equal(t, http.StatusServiceUnavailable, pe.Status)
}

func TestSetWebhook(t *testing.T) {
	a := server(t, http.StatusOK, `{"success":true}`, func(r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/subscriptions", r.URL.Path)
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.Equal(t, map[string]any{
			"url":          "https://example.com/hook",
			"update_types": []any{"message_created", "bot_started", "bot_stopped", "message_callback"},
			"secret":       "s",
		}, p)
	})

	require.NoError(t, a.SetWebhook(t.Context(), token, "https://example.com/hook", "s"))
}

func TestSetWebhookNotSuccess(t *testing.T) {
	a := server(t, http.StatusOK, `{"success":false,"code":"bad.url","message":"Invalid url"}`, nil)

	err := a.SetWebhook(t.Context(), token, "https://example.com/hook", "s")

	require.ErrorContains(t, err, "bad.url")
}

func TestAnswerCallback(t *testing.T) {
	a := server(t, http.StatusOK, `{"success":true}`, func(r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/answers", r.URL.Path)
		require.Equal(t, "cb-1", r.URL.Query().Get("callback_id"))
		var p map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&p))
		require.Empty(t, p)
	})

	require.NoError(t, a.AnswerCallback(t.Context(), token, "cb-1"))
}

func TestAnswerCallbackNotSuccess(t *testing.T) {
	a := server(t, http.StatusOK, `{"success":false,"code":"not.found","message":"callback not found"}`, nil)

	err := a.AnswerCallback(t.Context(), token, "cb-1")

	require.ErrorContains(t, err, "not.found")
}

func TestDeleteWebhook(t *testing.T) {
	const hook = "https://example.com/hook?channelId=1"
	for name, tc := range map[string]struct {
		subscribed string
		deleted    []string
	}{
		"subscribed":     {subscribed: hook, deleted: []string{hook}},
		"not subscribed": {subscribed: "https://example.com/other"},
	} {
		t.Run(name, func(t *testing.T) {
			var deleted []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, token, r.Header.Get("Authorization"))
				require.Equal(t, "/subscriptions", r.URL.Path)
				switch r.Method {
				case http.MethodGet:
					_ = json.NewEncoder(w).Encode(map[string]any{"subscriptions": []map[string]string{{"url": tc.subscribed}}})
				case http.MethodDelete:
					deleted = append(deleted, r.URL.Query().Get("url"))
					_, _ = io.WriteString(w, `{"success":true}`)
				}
			}))
			t.Cleanup(srv.Close)

			require.NoError(t, New(srv.URL, testutil.DiscardLog()).DeleteWebhook(t.Context(), token, hook))
			require.Equal(t, tc.deleted, deleted)
		})
	}
}

func TestDownloadURL(t *testing.T) {
	a := server(t, http.StatusOK, `{
		"recipient":{"chat_id":7,"chat_type":"dialog"},
		"body":{"mid":"mid.abc","attachments":[
			{"type":"sticker","payload":{"url":"https://cdn/sticker"}},
			{"type":"file","payload":{"url":"https://cdn/fresh.pdf","filename":"a.pdf"}}
		]}
	}`, func(r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/messages/mid.abc", r.URL.Path)
	})

	link, err := a.DownloadURL(t.Context(), token, "mid.abc:1")

	require.NoError(t, err)
	require.Equal(t, "https://cdn/fresh.pdf", link)
}

func TestDownloadURLNoAttachment(t *testing.T) {
	a := server(t, http.StatusOK, `{"body":{"mid":"mid.abc","attachments":[]}}`, nil)

	_, err := a.DownloadURL(t.Context(), token, "mid.abc:0")

	require.Error(t, err)
}

func TestDownloadURLInvalidRef(t *testing.T) {
	a := server(t, http.StatusOK, `{}`, nil)

	for _, ref := range []string{"mid.abc", "mid.abc:x", ":1", "mid.abc:-1"} {
		_, err := a.DownloadURL(t.Context(), token, ref)
		require.Error(t, err, ref)
	}
}
