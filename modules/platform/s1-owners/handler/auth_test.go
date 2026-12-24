package handler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	ownersroutes "s1_owners_api/handlers"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/access"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/internal/testutil"
	"system1/platform/s1-owners/handler"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/service"
	"system1/platform/s1-owners/store/sqlc"
	"system1/platform/s1-owners/token"
)

const (
	loginPath   = "/api/owners/auth/login"
	logoutPath  = "/api/owners/auth/logout"
	codePath    = "/api/owners/auth/code"
	mePath      = "/api/owners/me"
	contextPath = "/api/owners/context"

	testPrivateKey  = "dGVzdC1vd25lcnMtcHJpdmF0ZS1rZXktMzItYnl0ZXM="
	otherPrivateKey = "b3RoZXItb3duZXItcHJpdmF0ZS1rZXktMzItYnl0ZXM="
	testSecret      = "test-secret"
	testTokenTTL    = 720 * time.Hour
	testMaxAttempts = 5
	testCodeTTL     = 10 * time.Minute
	testResend      = time.Minute
	testCode        = "042917"
)

type fakeAuth struct {
	sqlc.Querier
	accessQueries
	calls int
	// codeHash и codeErr отдаёт UseLoginAttempt.
	codeHash string
	codeErr  error
	attempt  *sqlc.UseLoginAttemptParams
	// deleted — сколько кодов «удаляет» DeleteLoginCode.
	deleted   int64
	deleteArg *sqlc.DeleteLoginCodeParams
	// byEmailErrs по очереди отдаёт GetOwnerByEmail, когда очередь пуста — строку owner.
	byEmailErrs      []error
	byEmail          []string
	createErr        error
	created          *string
	createdWithNames *sqlc.CreateOwnerWithNamesParams
	owner            sqlc.GetOwnerWithRoleRow
	ownerErr         error
	ownerID          uuid.UUID
	update           *sqlc.UpdateOwnerParams
	// saved — сколько строк «меняет» SaveLoginCode, 0 — код запрашивали слишком недавно.
	saved   int64
	saveErr error
	save    *sqlc.SaveLoginCodeParams
}

func (f *fakeAuth) SaveLoginCode(_ context.Context, arg sqlc.SaveLoginCodeParams) (int64, error) {
	f.calls++
	f.save = &arg
	return f.saved, f.saveErr
}

// accessQueries даёт фейкам базы владельцев остальные методы запросов internal/access.
type accessQueries = accesssqlc.Querier

type fakeSender struct {
	err   error
	calls int
	to    string
	code  string
	ttl   time.Duration
}

func (f *fakeSender) SendLoginCode(_ context.Context, to, code string, ttl time.Duration) error {
	f.calls++
	f.to, f.code, f.ttl = to, code, ttl
	return f.err
}

func (f *fakeAuth) UseLoginAttempt(_ context.Context, arg sqlc.UseLoginAttemptParams) (string, error) {
	f.calls++
	f.attempt = &arg
	return f.codeHash, f.codeErr
}

func (f *fakeAuth) DeleteLoginCode(_ context.Context, arg sqlc.DeleteLoginCodeParams) (int64, error) {
	f.calls++
	f.deleteArg = &arg
	return f.deleted, nil
}

func (f *fakeAuth) GetOwnerByEmail(_ context.Context, email string) (sqlc.GetOwnerByEmailRow, error) {
	f.calls++
	f.byEmail = append(f.byEmail, email)
	if len(f.byEmailErrs) > 0 {
		err := f.byEmailErrs[0]
		f.byEmailErrs = f.byEmailErrs[1:]
		return sqlc.GetOwnerByEmailRow{}, err
	}
	return sqlc.GetOwnerByEmailRow(f.owner), nil
}

func (f *fakeAuth) CreateOwnerByEmail(_ context.Context, email string) (sqlc.CreateOwnerByEmailRow, error) {
	f.calls++
	f.created = &email
	if f.createErr != nil {
		return sqlc.CreateOwnerByEmailRow{}, f.createErr
	}
	row := f.owner
	row.Email = email
	return sqlc.CreateOwnerByEmailRow(row), nil
}

func (f *fakeAuth) GetOwnerWithRole(_ context.Context, id uuid.UUID) (sqlc.GetOwnerWithRoleRow, error) {
	f.calls++
	f.ownerID = id
	return f.owner, f.ownerErr
}

func (f *fakeAuth) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.owner.Role, f.ownerErr
}

func (f *fakeAuth) UpdateOwner(_ context.Context, arg sqlc.UpdateOwnerParams) (sqlc.UpdateOwnerRow, error) {
	f.calls++
	f.update = &arg
	if f.ownerErr != nil {
		return sqlc.UpdateOwnerRow{}, f.ownerErr
	}
	return sqlc.UpdateOwnerRow{
		ID:        arg.ID,
		Created:   f.owner.Created,
		FirstName: arg.FirstName,
		LastName:  arg.LastName,
		Email:     f.owner.Email,
	}, nil
}

func newTokens(t *testing.T, privateKey string, ttl time.Duration) *token.Issuer {
	t.Helper()
	tokens, err := token.NewIssuer(privateKey, ttl)
	require.NoError(t, err)
	return tokens
}

func setupAuth(t *testing.T, q *fakeAuth) (*echo.Echo, *token.Issuer) {
	t.Helper()
	return setupAuthWithSender(t, q, &fakeSender{})
}

func setupAuthWithSender(t *testing.T, q *fakeAuth, sender *fakeSender) (*echo.Echo, *token.Issuer) {
	t.Helper()
	return setupAuthFull(t, q, sender, oauth.Providers{})
}

func setupAuthFull(t *testing.T, q *fakeAuth, sender *fakeSender, providers oauth.Providers) (*echo.Echo, *token.Issuer) {
	t.Helper()
	return setupAuthAllowed(t, q, sender, providers, nil)
}

func setupAuthAllowed(t *testing.T, q *fakeAuth, sender *fakeSender, providers oauth.Providers, allowed []string) (*echo.Echo, *token.Issuer) {
	t.Helper()
	tokens := newTokens(t, testPrivateKey, testTokenTTL)
	e := httpx.New(testutil.DiscardLog())
	requireUser := auth.RequireActiveUser(tokens.PublicKey(), access.NewUsers(q))
	codes := service.CodeSettings{TTL: testCodeTTL, MaxAttempts: testMaxAttempts, ResendInterval: testResend}
	oauthClient := oauth.NewClient(httpx.NewExternalClient("oauth", time.Second, testutil.DiscardLog()), oauth.Settings{
		Providers:    providers,
		RedirectURI:  testRedirectURI,
		CookieSecret: testSecret,
		CookieTTL:    testOAuthCookieTTL,
	})
	login := service.NewLogin(q, tokens, sender, codes, service.NewAllowedEmails(allowed))
	oauthLogin := service.NewOAuthLogin(q, oauthClient, login)
	authHandler := handler.NewAuth(login, oauthLogin, service.NewProfile(q), testTokenTTL, testOAuthCookieTTL)
	ownersroutes.RouteAuthAPI(e, authHandler, handler.OnlyFor(mePath, requireUser))
	ownersroutes.RouteContextAPI(e, handler.NewContext(), requireUser)
	return e, tokens
}

func newAuthOwner(role string) sqlc.GetOwnerWithRoleRow {
	return sqlc.GetOwnerWithRoleRow{
		ID:      uuid.New(),
		Created: time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC),
		Email:   "ivan@example.com",
		Role:    role,
	}
}

func hash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func validCode(q *fakeAuth) {
	q.codeHash = hash(testCode)
	q.deleted = 1
}

func tokenCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	require.Equal(t, "s1_token", cookies[0].Name)
	return cookies[0]
}

func doWithToken(t *testing.T, e *echo.Echo, target, token string) *httptest.ResponseRecorder {
	t.Helper()
	return doWithTokenBody(t, e, http.MethodGet, target, token, nil)
}

func issueToken(t *testing.T, userID uuid.UUID, role string) string {
	t.Helper()
	token, err := newTokens(t, testPrivateKey, testTokenTTL).Issue(userID, role)
	require.NoError(t, err)
	return token
}

type requestWithExpectedResult struct {
	method, target string
	body           any
	status         int
}

func sendAsSignedInUser(t *testing.T, e *echo.Echo, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return doWithTokenBody(t, e, method, target, issueToken(t, uuid.New(), "classic"), body)
}

func doWithTokenBody(t *testing.T, e *echo.Echo, method, target, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "s1_token", Value: token})
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestLoginExistingOwner(t *testing.T) {
	q := &fakeAuth{owner: newAuthOwner("classic")}
	validCode(q)
	e, tokens := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "Ivan@Example.com", Code: testCode})

	require.Equal(t, http.StatusOK, rec.Code)
	got := testutil.DecodeJSON[ownersapi.OwnerDto](t, rec)
	require.Equal(t, q.owner.ID.String(), got.Id)
	require.Equal(t, "ivan@example.com", got.Email)
	require.Equal(t, sqlc.UseLoginAttemptParams{Email: "ivan@example.com", MaxAttempts: testMaxAttempts}, *q.attempt)
	require.Equal(t, sqlc.DeleteLoginCodeParams{Email: "ivan@example.com", CodeHash: hash(testCode)}, *q.deleteArg)
	require.Nil(t, q.created)

	cookie := tokenCookie(t, rec)
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, "/", cookie.Path)
	require.Equal(t, int(testTokenTTL.Seconds()), cookie.MaxAge)
	id, err := auth.Parse(tokens.PublicKey(), cookie.Value)
	require.NoError(t, err)
	require.Equal(t, q.owner.ID, id)
}

func TestLoginCreatesOwner(t *testing.T) {
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	validCode(q)
	e, _ := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "New@Example.com", Code: testCode})

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, q.created)
	require.Equal(t, "new@example.com", *q.created)
	require.Equal(t, "new@example.com", testutil.DecodeJSON[ownersapi.OwnerDto](t, rec).Email)
	tokenCookie(t, rec)
}

func TestLoginOwnerCreatedConcurrently(t *testing.T) {
	q := &fakeAuth{
		owner:       newAuthOwner("classic"),
		byEmailErrs: []error{pgx.ErrNoRows},
		createErr:   pgx.ErrNoRows,
	}
	validCode(q)
	e, _ := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

	require.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, q.byEmail, 2)
	require.Equal(t, q.owner.ID.String(), testutil.DecodeJSON[ownersapi.OwnerDto](t, rec).Id)
}

func TestLoginAllowedEmail(t *testing.T) {
	q := &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}
	validCode(q)
	e, _ := setupAuthAllowed(t, q, &fakeSender{}, oauth.Providers{}, []string{"petr@example.com", " Ivan@Example.com"})

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, q.created)
	require.Equal(t, "ivan@example.com", *q.created)
	tokenCookie(t, rec)
}

func TestLoginEmailNotAllowed(t *testing.T) {
	tests := []struct {
		name string
		q    *fakeAuth
	}{
		{"existing owner", &fakeAuth{owner: newAuthOwner("classic")}},
		{"new owner", &fakeAuth{owner: newAuthOwner("classic"), byEmailErrs: []error{pgx.ErrNoRows}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validCode(tt.q)
			e, _ := setupAuthAllowed(t, tt.q, &fakeSender{}, oauth.Providers{}, []string{"petr@example.com"})

			rec := testutil.Do(t, e, http.MethodPost, loginPath,
				ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Empty(t, tt.q.byEmail)
			require.Nil(t, tt.q.created)
			for _, c := range rec.Result().Cookies() {
				require.NotEqual(t, "s1_token", c.Name)
			}
		})
	}
}

func TestLoginRejected(t *testing.T) {
	tests := []struct {
		name  string
		setup func(q *fakeAuth)
	}{
		{"no active code", func(q *fakeAuth) { q.codeErr = pgx.ErrNoRows }},
		{"wrong code", func(q *fakeAuth) { q.codeHash = hash("111111") }},
		{"code already used", func(q *fakeAuth) { q.codeHash = hash(testCode) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := &fakeAuth{owner: newAuthOwner("classic")}
			tt.setup(q)
			e, _ := setupAuth(t, q)

			rec := testutil.Do(t, e, http.MethodPost, loginPath,
				ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			require.Empty(t, rec.Result().Cookies())
			require.Empty(t, q.byEmail)
			require.Nil(t, q.created)
		})
	}
}

func TestLoginWrongCodeKeepsCode(t *testing.T) {
	q := &fakeAuth{codeHash: hash("111111")}
	e, _ := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.NotNil(t, q.attempt)
	require.Nil(t, q.deleteArg)
}

func TestLoginInvalid(t *testing.T) {
	tests := []struct {
		name string
		req  ownersapi.LoginRequest
	}{
		{"no email", ownersapi.LoginRequest{Code: testCode}},
		{"bad email", ownersapi.LoginRequest{Email: "Ivan <ivan@example.com>", Code: testCode}},
		{"no code", ownersapi.LoginRequest{Email: "ivan@example.com"}},
		{"short code", ownersapi.LoginRequest{Email: "ivan@example.com", Code: "12345"}},
		{"letters in code", ownersapi.LoginRequest{Email: "ivan@example.com", Code: "12345a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := &fakeAuth{}
			e, _ := setupAuth(t, q)

			rec := testutil.Do(t, e, http.MethodPost, loginPath, tt.req)

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Zero(t, q.calls)
		})
	}
}

func TestLoginDBError(t *testing.T) {
	q := &fakeAuth{codeErr: errors.New("connection refused")}
	e, _ := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, loginPath,
		ownersapi.LoginRequest{Email: "ivan@example.com", Code: testCode})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, rec.Result().Cookies())
}

func TestLogout(t *testing.T) {
	q := &fakeAuth{}
	e, _ := setupAuth(t, q)

	rec := testutil.Do(t, e, http.MethodPost, logoutPath, nil)

	require.Equal(t, http.StatusNoContent, rec.Code)
	cookie := tokenCookie(t, rec)
	require.Empty(t, cookie.Value)
	require.Contains(t, rec.Header().Get("Set-Cookie"), "Max-Age=0")
	require.True(t, cookie.HttpOnly)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	require.Equal(t, "/", cookie.Path)
	require.Zero(t, q.calls)
}

func TestSendCode(t *testing.T) {
	q := &fakeAuth{saved: 1}
	sender := &fakeSender{}
	e, _ := setupAuthWithSender(t, q, sender)

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "Ivan@Example.com"})

	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, 1, sender.calls)
	require.Equal(t, "ivan@example.com", sender.to)
	require.Regexp(t, `^[0-9]{6}$`, sender.code)
	require.Equal(t, testCodeTTL, sender.ttl)
	require.Equal(t, "ivan@example.com", q.save.Email)
	require.Equal(t, hash(sender.code), q.save.CodeHash)
	require.Equal(t, testCodeTTL.Microseconds(), q.save.Ttl.Microseconds)
	require.Equal(t, testResend.Microseconds(), q.save.ResendInterval.Microseconds)
	require.Nil(t, q.deleteArg)
}

func TestSendCodeAllowedEmail(t *testing.T) {
	sender := &fakeSender{}
	e, _ := setupAuthAllowed(t, &fakeAuth{saved: 1}, sender, oauth.Providers{}, []string{" Ivan@Example.com", "petr@example.com"})

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "IVAN@example.com"})

	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, 1, sender.calls)
}

func TestSendCodeEmailNotAllowed(t *testing.T) {
	q := &fakeAuth{saved: 1}
	sender := &fakeSender{}
	e, _ := setupAuthAllowed(t, q, sender, oauth.Providers{}, []string{"petr@example.com"})

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "ivan@example.com"})

	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, sender.calls)
	require.Nil(t, q.save)
}

func TestSendCodeNewCodeEachTime(t *testing.T) {
	sender := &fakeSender{}
	e, _ := setupAuthWithSender(t, &fakeAuth{saved: 1}, sender)
	codes := map[string]bool{}
	for range 5 {
		rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "ivan@example.com"})
		require.Equal(t, http.StatusNoContent, rec.Code)
		codes[sender.code] = true
	}
	require.Greater(t, len(codes), 1)
}

func TestSendCodeTooOften(t *testing.T) {
	q := &fakeAuth{saved: 0}
	sender := &fakeSender{}
	e, _ := setupAuthWithSender(t, q, sender)

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "ivan@example.com"})

	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	require.Zero(t, sender.calls)
}

func TestSendCodeMailFails(t *testing.T) {
	q := &fakeAuth{saved: 1, deleted: 1}
	sender := &fakeSender{err: errors.New("smtp: connection refused")}
	e, _ := setupAuthWithSender(t, q, sender)

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "ivan@example.com"})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotNil(t, q.deleteArg)
	require.Equal(t, sqlc.DeleteLoginCodeParams{Email: "ivan@example.com", CodeHash: hash(sender.code)}, *q.deleteArg)
}

func TestSendCodeInvalid(t *testing.T) {
	for _, email := range []string{"", "not-an-email", "Ivan <ivan@example.com>"} {
		t.Run(email, func(t *testing.T) {
			q := &fakeAuth{saved: 1}
			sender := &fakeSender{}
			e, _ := setupAuthWithSender(t, q, sender)

			rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: email})

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Zero(t, q.calls)
			require.Zero(t, sender.calls)
		})
	}
}

func TestSendCodeDBError(t *testing.T) {
	sender := &fakeSender{}
	e, _ := setupAuthWithSender(t, &fakeAuth{saveErr: errors.New("connection refused")}, sender)

	rec := testutil.Do(t, e, http.MethodPost, codePath, ownersapi.SendCodeRequest{Email: "ivan@example.com"})

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Zero(t, sender.calls)
}

func TestGetMe(t *testing.T) {
	q := &fakeAuth{owner: newAuthOwner("classic")}
	e, tokens := setupAuth(t, q)
	token, err := tokens.Issue(q.owner.ID, "classic")
	require.NoError(t, err)

	rec := doWithToken(t, e, mePath, token)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, q.owner.ID, q.ownerID)
	got := testutil.DecodeJSON[ownersapi.OwnerDto](t, rec)
	require.Equal(t, q.owner.ID.String(), got.Id)
	require.Equal(t, "ivan@example.com", got.Email)
}

func TestGetMeRemovedOwner(t *testing.T) {
	q := &fakeAuth{ownerErr: pgx.ErrNoRows}
	e, tokens := setupAuth(t, q)
	token, err := tokens.Issue(uuid.New(), "classic")
	require.NoError(t, err)

	rec := doWithToken(t, e, mePath, token)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestUpdateMe(t *testing.T) {
	q := &fakeAuth{owner: newAuthOwner("classic")}
	e, tokens := setupAuth(t, q)
	token, err := tokens.Issue(q.owner.ID, "classic")
	require.NoError(t, err)

	rec := doWithTokenBody(t, e, http.MethodPut, mePath, token, ownersapi.UpdateMeRequest{FirstName: "  Иван ", LastName: "Петров"})

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, sqlc.UpdateOwnerParams{ID: q.owner.ID, FirstName: ptr("Иван"), LastName: ptr("Петров")}, *q.update)
	require.Equal(t, ownersapi.OwnerDto{
		Id:        q.owner.ID.String(),
		FirstName: "Иван",
		LastName:  "Петров",
		Email:     "ivan@example.com",
		Created:   q.owner.Created,
	}, testutil.DecodeJSON[ownersapi.OwnerDto](t, rec))
}

func TestUpdateMeInvalid(t *testing.T) {
	for name, req := range map[string]ownersapi.UpdateMeRequest{
		"blank first name":  {FirstName: "   ", LastName: "Петров"},
		"missing last name": {FirstName: "Иван"},
		"long last name":    {FirstName: "Иван", LastName: strings.Repeat("я", 256)},
	} {
		t.Run(name, func(t *testing.T) {
			q := &fakeAuth{owner: newAuthOwner("classic")}
			e, tokens := setupAuth(t, q)
			token, err := tokens.Issue(q.owner.ID, "classic")
			require.NoError(t, err)

			rec := doWithTokenBody(t, e, http.MethodPut, mePath, token, req)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Zero(t, q.calls)
		})
	}
}

func TestUpdateMeRemovedOwner(t *testing.T) {
	q := &fakeAuth{ownerErr: pgx.ErrNoRows}
	e, tokens := setupAuth(t, q)
	token, err := tokens.Issue(uuid.New(), "classic")
	require.NoError(t, err)

	rec := doWithTokenBody(t, e, http.MethodPut, mePath, token, ownersapi.UpdateMeRequest{FirstName: "Иван", LastName: "Петров"})

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestTokenRequired(t *testing.T) {
	expired, err := newTokens(t, testPrivateKey, -time.Minute).Issue(uuid.New(), "classic")
	require.NoError(t, err)
	foreign, err := newTokens(t, otherPrivateKey, time.Hour).Issue(uuid.New(), "classic")
	require.NoError(t, err)
	tests := []struct {
		name  string
		token string
	}{
		{"no cookie", ""},
		{"garbage", "not-a-jwt"},
		{"expired", expired},
		{"other key", foreign},
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, mePath},
		{http.MethodPut, mePath},
		{http.MethodGet, contextPath},
	} {
		for _, tt := range tests {
			t.Run(route.method+" "+route.path+" "+tt.name, func(t *testing.T) {
				q := &fakeAuth{owner: newAuthOwner("classic")}
				e, _ := setupAuth(t, q)

				rec := doWithTokenBody(t, e, route.method, route.path, tt.token, ownersapi.UpdateMeRequest{FirstName: "Иван", LastName: "Петров"})

				require.Equal(t, http.StatusUnauthorized, rec.Code)
				require.Zero(t, q.calls)
			})
		}
	}
}
