package handler_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	"system1/platform/internal/auth"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
)

const (
	oauthStartPath  = "/api/owners/oauth/"
	oauthFinishPath = "/api/owners/oauth"

	testRedirectURI    = "https://system1.example/api/owners/oauth"
	testOAuthCookieTTL = 10 * time.Minute
	testAccessToken    = "provider-access-token"
	testProviderCode   = "provider-code"
	testDeviceID       = "device-1"

	// headerProvider берёт данные владельца GET-запросом с токеном в заголовке, formProvider — POST-формой.
	headerProvider = "hdr"
	formProvider   = "frm"
)

func (f *fakeAuth) CreateOwnerWithNames(_ context.Context, arg sqlc.CreateOwnerWithNamesParams) (sqlc.CreateOwnerWithNamesRow, error) {
	f.calls++
	f.createdWithNames = &arg
	if f.createErr != nil {
		return sqlc.CreateOwnerWithNamesRow{}, f.createErr
	}
	row := f.owner
	row.Email = arg.Email
	row.FirstName = arg.FirstName
	row.LastName = arg.LastName
	return sqlc.CreateOwnerWithNamesRow(row), nil
}

// fakeProvider подменяет провайдера OAuth: отдаёт токен и данные владельца и запоминает, что ему прислали.
type fakeProvider struct {
	srv *httptest.Server
	mu  sync.Mutex
	// userInfo отдаётся на запрос данных владельца с верным токеном.
	userInfo   map[string]any
	tokenForm  url.Values
	infoMethod string
	infoAuth   string
	infoForm   url.Values
	calls      int
}

func newFakeProvider(t *testing.T, userInfo map[string]any) *fakeProvider {
	t.Helper()
	p := &fakeProvider{userInfo: userInfo}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.calls++
		p.tokenForm = r.PostForm
		if r.PostForm.Get("code") != testProviderCode {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "bad code"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": testAccessToken, "token_type": "bearer"})
	})
	info := func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.calls++
		p.infoMethod = r.Method
		p.infoAuth = r.Header.Get("Authorization")
		p.infoForm = r.PostForm
		if p.infoAuth != "OAuth "+testAccessToken && r.PostForm.Get("access_token") != testAccessToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(p.userInfo)
	}
	mux.HandleFunc("GET /info", info)
	mux.HandleFunc("POST /info", info)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

// providers возвращает двух провайдеров на этом фейке: в стиле Яндекс ID и в стиле VK ID.
func (p *fakeProvider) providers() service.OAuthProviders {
	return service.OAuthProviders{
		headerProvider: {
			ClientID:       "hdr-client",
			AuthURL:        "https://id.hdr.example/authorize",
			TokenURL:       p.srv.URL + "/token",
			UserInfoURL:    p.srv.URL + "/info?format=json",
			UserInfoMethod: service.UserInfoHeader,
			EmailPath:      "default_email",
			FirstNamePath:  "first_name",
			LastNamePath:   "last_name",
		},
		formProvider: {
			ClientID:             "frm-client",
			AuthURL:              "https://id.frm.example/authorize",
			TokenURL:             p.srv.URL + "/token",
			UserInfoURL:          p.srv.URL + "/info",
			UserInfoMethod:       service.UserInfoForm,
			Scope:                "email",
			EmailPath:            "user.email",
			FirstNamePath:        "user.first_name",
			LastNamePath:         "user.last_name",
			TokenWithDeviceID:    true,
			TokenWithRedirectURI: true,
		},
	}
}

func cookieNamed(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	require.Failf(t, "cookie not set", "cookie %s", name)
	return nil
}

func hasCookie(rec *httptest.ResponseRecorder, name string) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return true
		}
	}
	return false
}

// startOAuth начинает вход через provider и возвращает адрес страницы провайдера и cookie s1_oauth.
func startOAuth(t *testing.T, e *echo.Echo, provider string) (*url.URL, *http.Cookie) {
	t.Helper()
	rec := doWithToken(t, e, oauthStartPath+provider, "")
	require.Equal(t, http.StatusFound, rec.Code)
	loc, err := url.Parse(rec.Header().Get(echo.HeaderLocation))
	require.NoError(t, err)
	return loc, cookieNamed(t, rec, "s1_oauth")
}

// finishOAuth возвращает браузер от провайдера с query и cookie s1_oauth, nil — без cookie.
func finishOAuth(t *testing.T, e *echo.Echo, query url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, oauthFinishPath+"?"+query.Encode(), nil)
	if cookie != nil {
		req.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// requireOAuthCookieCleared проверяет, что ответ удаляет cookie s1_oauth.
func requireOAuthCookieCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	c := cookieNamed(t, rec, "s1_oauth")
	require.Empty(t, c.Value)
	require.Negative(t, c.MaxAge)
	require.Equal(t, "/api/owners/oauth", c.Path)
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestStartOAuth(t *testing.T) {
	p := newFakeProvider(t, nil)
	e, _ := setupAuthFull(t, &fakeAuth{}, &fakeSender{}, p.providers())

	loc, cookie := startOAuth(t, e, formProvider)

	require.Equal(t, "https", loc.Scheme)
	require.Equal(t, "id.frm.example", loc.Host)
	require.Equal(t, "/authorize", loc.Path)
	q := loc.Query()
	require.Equal(t, "code", q.Get("response_type"))
	require.Equal(t, "frm-client", q.Get("client_id"))
	require.Equal(t, testRedirectURI, q.Get("redirect_uri"))
	require.Equal(t, "email", q.Get("scope"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Len(t, q.Get("state"), 43)
	require.Len(t, q.Get("code_challenge"), 43)

	require.NotEmpty(t, cookie.Value)
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	require.Equal(t, "/api/owners/oauth", cookie.Path)
	require.Equal(t, int(testOAuthCookieTTL.Seconds()), cookie.MaxAge)
	require.Zero(t, p.calls)
}

func TestStartOAuthWithoutScope(t *testing.T) {
	p := newFakeProvider(t, nil)
	e, _ := setupAuthFull(t, &fakeAuth{}, &fakeSender{}, p.providers())

	loc, _ := startOAuth(t, e, headerProvider)

	require.Equal(t, "id.hdr.example", loc.Host)
	require.False(t, loc.Query().Has("scope"))
	require.Equal(t, testRedirectURI, loc.Query().Get("redirect_uri"))
}

func TestStartOAuthUnknownProvider(t *testing.T) {
	p := newFakeProvider(t, nil)
	e, _ := setupAuthFull(t, &fakeAuth{}, &fakeSender{}, p.providers())

	rec := doWithToken(t, e, oauthStartPath+"google", "")

	require.Equal(t, http.StatusNotFound, rec.Code)
	require.False(t, hasCookie(rec, "s1_oauth"))
}

func TestFinishOAuthFormCreatesOwnerWithNames(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"user": map[string]any{
		"user_id":    "42",
		"email":      "Ivan@Example.com",
		"first_name": "Иван",
		"last_name":  "Петров",
	}})
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	e, tokens := setupAuthFull(t, q, &fakeSender{}, p.providers())
	loc, cookie := startOAuth(t, e, formProvider)
	state := loc.Query().Get("state")

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {state}, "device_id": {testDeviceID}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/dashboard", rec.Header().Get(echo.HeaderLocation))
	requireOAuthCookieCleared(t, rec)
	token := cookieNamed(t, rec, "s1_token")
	require.True(t, token.HttpOnly)
	require.True(t, token.Secure)
	require.Equal(t, http.SameSiteStrictMode, token.SameSite)
	require.Equal(t, "/", token.Path)
	require.Equal(t, int(testTokenTTL.Seconds()), token.MaxAge)
	id, err := auth.Parse(tokens.PublicKey(), token.Value)
	require.NoError(t, err)
	require.Equal(t, q.owner.ID, id)

	require.Equal(t, []string{"ivan@example.com"}, q.byEmail)
	require.NotNil(t, q.createdWithNames)
	require.Equal(t, "ivan@example.com", q.createdWithNames.Email)
	require.Equal(t, "Иван", *q.createdWithNames.FirstName)
	require.Equal(t, "Петров", *q.createdWithNames.LastName)

	require.Equal(t, "authorization_code", p.tokenForm.Get("grant_type"))
	require.Equal(t, testProviderCode, p.tokenForm.Get("code"))
	require.Equal(t, "frm-client", p.tokenForm.Get("client_id"))
	require.Equal(t, loc.Query().Get("code_challenge"), challengeOf(p.tokenForm.Get("code_verifier")))
	require.Equal(t, testDeviceID, p.tokenForm.Get("device_id"))
	require.Equal(t, state, p.tokenForm.Get("state"))
	require.Equal(t, testRedirectURI, p.tokenForm.Get("redirect_uri"))
	require.False(t, p.tokenForm.Has("client_secret"))

	require.Equal(t, http.MethodPost, p.infoMethod)
	require.Empty(t, p.infoAuth)
	require.Equal(t, "frm-client", p.infoForm.Get("client_id"))
	require.Equal(t, testAccessToken, p.infoForm.Get("access_token"))
}

func TestFinishOAuthHeaderCreatesOwnerWithoutNames(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"id": "1", "default_email": "ivan@example.com"})
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	e, _ := setupAuthFull(t, q, &fakeSender{}, p.providers())
	loc, cookie := startOAuth(t, e, headerProvider)

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {loc.Query().Get("state")}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/dashboard", rec.Header().Get(echo.HeaderLocation))
	cookieNamed(t, rec, "s1_token")
	require.NotNil(t, q.createdWithNames)
	require.Equal(t, "ivan@example.com", q.createdWithNames.Email)
	require.Nil(t, q.createdWithNames.FirstName)
	require.Nil(t, q.createdWithNames.LastName)

	require.Equal(t, "hdr-client", p.tokenForm.Get("client_id"))
	require.Equal(t, loc.Query().Get("code_challenge"), challengeOf(p.tokenForm.Get("code_verifier")))
	require.False(t, p.tokenForm.Has("device_id"))
	require.False(t, p.tokenForm.Has("state"))
	require.False(t, p.tokenForm.Has("redirect_uri"))

	require.Equal(t, http.MethodGet, p.infoMethod)
	require.Equal(t, "OAuth "+testAccessToken, p.infoAuth)
}

func TestFinishOAuthAllowedEmail(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"id": "1", "default_email": "Ivan@Example.com"})
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	e, _ := setupAuthAllowed(t, q, &fakeSender{}, p.providers(), []string{"petr@example.com", "ivan@example.com"})
	loc, cookie := startOAuth(t, e, headerProvider)

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {loc.Query().Get("state")}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/dashboard", rec.Header().Get(echo.HeaderLocation))
	require.NotNil(t, q.createdWithNames)
	require.Equal(t, "ivan@example.com", q.createdWithNames.Email)
	cookieNamed(t, rec, "s1_token")
}

func TestFinishOAuthEmailNotAllowed(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"id": "1", "default_email": "ivan@example.com"})
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	e, _ := setupAuthAllowed(t, q, &fakeSender{}, p.providers(), []string{"petr@example.com"})
	loc, cookie := startOAuth(t, e, headerProvider)

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {loc.Query().Get("state")}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/login?error=not_allowed", rec.Header().Get(echo.HeaderLocation))
	requireOAuthCookieCleared(t, rec)
	require.Empty(t, q.byEmail)
	require.Nil(t, q.createdWithNames)
	for _, c := range rec.Result().Cookies() {
		require.NotEqual(t, "s1_token", c.Name)
	}
}

func TestFinishOAuthExistingOwnerKeepsNames(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"default_email": "IVAN@example.com", "first_name": "Другое", "last_name": "Имя"})
	q := &fakeAuth{owner: newAuthOwner("classic")}
	e, tokens := setupAuthFull(t, q, &fakeSender{}, p.providers())
	loc, cookie := startOAuth(t, e, headerProvider)

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {loc.Query().Get("state")}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/dashboard", rec.Header().Get(echo.HeaderLocation))
	id, err := auth.Parse(tokens.PublicKey(), cookieNamed(t, rec, "s1_token").Value)
	require.NoError(t, err)
	require.Equal(t, q.owner.ID, id)
	require.Equal(t, []string{"ivan@example.com"}, q.byEmail)
	require.Nil(t, q.createdWithNames)
	require.Nil(t, q.created)
}

func TestFinishOAuthOwnerCreatedConcurrently(t *testing.T) {
	p := newFakeProvider(t, map[string]any{"default_email": "ivan@example.com"})
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}, createErr: pgx.ErrNoRows}
	e, tokens := setupAuthFull(t, q, &fakeSender{}, p.providers())
	loc, cookie := startOAuth(t, e, headerProvider)

	rec := finishOAuth(t, e, url.Values{"code": {testProviderCode}, "state": {loc.Query().Get("state")}}, cookie)

	require.Equal(t, http.StatusFound, rec.Code)
	require.Len(t, q.byEmail, 2)
	id, err := auth.Parse(tokens.PublicKey(), cookieNamed(t, rec, "s1_token").Value)
	require.NoError(t, err)
	require.Equal(t, q.owner.ID, id)
}

func TestFinishOAuthRejected(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		userInfo map[string]any
		// query собирает параметры возврата из state, который сервис передал провайдеру.
		query     func(state string) url.Values
		noCookie  bool
		badCookie bool
		reason    string
		// providerCalled — дошло ли дело до вызовов провайдера.
		providerCalled bool
	}{
		{
			name:     "state mismatch",
			provider: headerProvider,
			query: func(string) url.Values {
				return url.Values{"code": {testProviderCode}, "state": {"other-state"}}
			},
			reason: "failed",
		},
		{
			name:     "no state",
			provider: headerProvider,
			query:    func(string) url.Values { return url.Values{"code": {testProviderCode}} },
			reason:   "failed",
		},
		{
			name:     "missing cookie",
			provider: headerProvider,
			query: func(state string) url.Values {
				return url.Values{"code": {testProviderCode}, "state": {state}}
			},
			noCookie: true,
			reason:   "failed",
		},
		{
			name:     "tampered cookie",
			provider: headerProvider,
			query: func(state string) url.Values {
				return url.Values{"code": {testProviderCode}, "state": {state}}
			},
			badCookie: true,
			reason:    "failed",
		},
		{
			name:     "access denied",
			provider: formProvider,
			query: func(state string) url.Values {
				return url.Values{"error": {"access_denied"}, "error_description": {"user denied"}, "state": {state}}
			},
			reason: "denied",
		},
		{
			name:     "other provider error",
			provider: formProvider,
			query: func(state string) url.Values {
				return url.Values{"error": {"server_error"}, "state": {state}}
			},
			reason: "failed",
		},
		{
			name:     "no code",
			provider: headerProvider,
			query:    func(state string) url.Values { return url.Values{"state": {state}} },
			reason:   "failed",
		},
		{
			name:     "no device id",
			provider: formProvider,
			query: func(state string) url.Values {
				return url.Values{"code": {testProviderCode}, "state": {state}}
			},
			reason: "failed",
		},
		{
			name:     "code rejected by provider",
			provider: headerProvider,
			query: func(state string) url.Values {
				return url.Values{"code": {"wrong"}, "state": {state}}
			},
			reason:         "failed",
			providerCalled: true,
		},
		{
			name:     "no email",
			provider: formProvider,
			userInfo: map[string]any{"user": map[string]any{"first_name": "Иван"}},
			query: func(state string) url.Values {
				return url.Values{"code": {testProviderCode}, "state": {state}, "device_id": {testDeviceID}}
			},
			reason:         "no_email",
			providerCalled: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newFakeProvider(t, tt.userInfo)
			q := &fakeAuth{owner: newAuthOwner("classic")}
			e, _ := setupAuthFull(t, q, &fakeSender{}, p.providers())
			loc, cookie := startOAuth(t, e, tt.provider)
			if tt.noCookie {
				cookie = nil
			}
			if tt.badCookie {
				cookie.Value += "x"
			}

			rec := finishOAuth(t, e, tt.query(loc.Query().Get("state")), cookie)

			require.Equal(t, http.StatusFound, rec.Code)
			require.Equal(t, "/login?error="+tt.reason, rec.Header().Get(echo.HeaderLocation))
			requireOAuthCookieCleared(t, rec)
			require.False(t, hasCookie(rec, "s1_token"))
			require.Zero(t, q.calls)
			if !tt.providerCalled {
				require.Zero(t, p.calls)
			}
		})
	}
}
