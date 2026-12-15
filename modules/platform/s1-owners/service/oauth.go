package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

const (
	// oauthRandomBytes — сколько случайных байт в state и code_verifier, в base64url это 43 символа.
	oauthRandomBytes = 32
	// oauthAudience отличает JWT из cookie s1_oauth от токена владельца.
	oauthAudience = "s1_oauth"
	// oauthAccessDenied — код ошибки провайдера, когда владелец отменил вход.
	oauthAccessDenied = "access_denied"
	// maxProviderResponse — сколько байт ответа провайдера читаем.
	maxProviderResponse = 1 << 20
	// maxNameLen — длина колонок first_name и last_name.
	maxNameLen = 255
)

var (
	// ErrOAuthDenied — владелец отменил вход у провайдера.
	ErrOAuthDenied = errors.New("oauth: access denied")
	// ErrOAuthNoEmail — провайдер не передал email владельца.
	ErrOAuthNoEmail = errors.New("oauth: no email")
	// ErrOAuthNotAllowed — email владельца нет в списке тех, кому можно войти.
	ErrOAuthNotAllowed = errors.New("oauth: email not allowed")
)

// OAuthSettings — провайдеры, общий адрес возврата, секрет и срок жизни cookie s1_oauth.
type OAuthSettings struct {
	Providers   OAuthProviders
	RedirectURI string
	Secret      string
	CookieTTL   time.Duration
	Allowed     AllowedEmails
}

// OAuthStart — куда отправить браузер и что положить в cookie s1_oauth.
type OAuthStart struct {
	URL    string
	Cookie string
}

// OAuthCallback — параметры, с которыми провайдер вернул браузер.
type OAuthCallback struct {
	Code             string
	State            string
	DeviceID         string
	Error            string
	ErrorDescription string
}

// OAuth входит через провайдеров OAuth с PKCE и без client_secret.
type OAuth struct {
	q        sqlc.Querier
	tokens   *Tokens
	http     *http.Client
	settings OAuthSettings
}

func NewOAuth(q sqlc.Querier, tokens *Tokens, hc *http.Client, settings OAuthSettings) *OAuth {
	return &OAuth{q: q, tokens: tokens, http: hc, settings: settings}
}

type oauthClaims struct {
	jwt.RegisteredClaims
	Provider string `json:"provider"`
	State    string `json:"state"`
	Verifier string `json:"verifier"`
}

// Start готовит вход через провайдера: адрес его страницы входа и подписанные state и code_verifier для cookie.
func (s *OAuth) Start(provider string) (OAuthStart, error) {
	p, ok := s.settings.Providers[provider]
	if !ok {
		return OAuthStart{}, apperr.NotFound("provider not found")
	}
	state, err := randomString()
	if err != nil {
		return OAuthStart{}, err
	}
	verifier, err := randomString()
	if err != nil {
		return OAuthStart{}, err
	}
	now := time.Now()
	cookie, err := jwt.NewWithClaims(jwt.SigningMethodHS256, oauthClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{oauthAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.settings.CookieTTL)),
		},
		Provider: provider,
		State:    state,
		Verifier: verifier,
	}).SignedString([]byte(s.settings.Secret))
	if err != nil {
		return OAuthStart{}, fmt.Errorf("sign oauth cookie: %w", err)
	}
	u, err := url.Parse(p.AuthURL)
	if err != nil {
		return OAuthStart{}, fmt.Errorf("parse auth url: %w", err)
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", s.settings.RedirectURI)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	if p.Scope != "" {
		q.Set("scope", p.Scope)
	}
	u.RawQuery = q.Encode()
	return OAuthStart{URL: u.String(), Cookie: cookie}, nil
}

// Finish проверяет ответ провайдера, берёт у него email и имя и выпускает токен владельца с этим email.
func (s *OAuth) Finish(ctx context.Context, cookie string, cb OAuthCallback) (string, error) {
	if cookie == "" {
		return "", errors.New("oauth cookie missing")
	}
	c, err := s.parseCookie(cookie)
	if err != nil {
		return "", err
	}
	if cb.Error == oauthAccessDenied {
		return "", fmt.Errorf("%w: %s", ErrOAuthDenied, cb.ErrorDescription)
	}
	if cb.Error != "" {
		return "", fmt.Errorf("oauth provider %s error %s: %s", c.Provider, cb.Error, cb.ErrorDescription)
	}
	if subtle.ConstantTimeCompare([]byte(cb.State), []byte(c.State)) != 1 {
		return "", errors.New("oauth state mismatch")
	}
	p, ok := s.settings.Providers[c.Provider]
	if !ok {
		return "", fmt.Errorf("oauth provider %s not configured", c.Provider)
	}
	if cb.Code == "" {
		return "", errors.New("oauth code missing")
	}
	if p.TokenWithDeviceID && cb.DeviceID == "" {
		return "", errors.New("oauth device_id missing")
	}
	accessToken, err := s.exchange(ctx, p, cb, c.Verifier)
	if err != nil {
		return "", fmt.Errorf("oauth provider %s: %w", c.Provider, err)
	}
	info, err := s.userInfo(ctx, p, accessToken)
	if err != nil {
		return "", fmt.Errorf("oauth provider %s: %w", c.Provider, err)
	}
	email := strings.ToLower(strings.TrimSpace(valueAt(info, p.EmailPath)))
	if email == "" {
		return "", fmt.Errorf("%w from provider %s", ErrOAuthNoEmail, c.Provider)
	}
	if !s.settings.Allowed.Allows(email) {
		return "", ErrOAuthNotAllowed
	}
	first := providerName(valueAt(info, p.FirstNamePath))
	last := providerName(valueAt(info, p.LastNamePath))
	row, err := ownerByEmail(ctx, s.q, email, func() (sqlc.GetOwnerWithRoleRow, error) {
		created, err := s.q.CreateOwnerWithNames(ctx, sqlc.CreateOwnerWithNamesParams{
			Email:     email,
			FirstName: nullable(first),
			LastName:  nullable(last),
		})
		return sqlc.GetOwnerWithRoleRow(created), err
	})
	if err != nil {
		return "", err
	}
	return s.tokens.Issue(row.ID, row.Role)
}

func (s *OAuth) parseCookie(cookie string) (oauthClaims, error) {
	var c oauthClaims
	_, err := jwt.ParseWithClaims(cookie, &c, func(*jwt.Token) (any, error) { return []byte(s.settings.Secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(oauthAudience),
	)
	if err != nil {
		return oauthClaims{}, fmt.Errorf("parse oauth cookie: %w", err)
	}
	return c, nil
}

// exchange меняет код от провайдера на access token.
func (s *OAuth) exchange(ctx context.Context, p OAuthProvider, cb OAuthCallback, verifier string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {cb.Code},
		"code_verifier": {verifier},
		"client_id":     {p.ClientID},
	}
	if p.TokenWithDeviceID {
		form.Set("device_id", cb.DeviceID)
		form.Set("state", cb.State)
	}
	if p.TokenWithRedirectURI {
		form.Set("redirect_uri", s.settings.RedirectURI)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var body struct {
		AccessToken      string `json:"access_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := s.do(req, &body); err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("token: no access token, error %s: %s", body.Error, body.ErrorDescription)
	}
	return body.AccessToken, nil
}

// userInfo запрашивает данные владельца у провайдера.
func (s *OAuth) userInfo(ctx context.Context, p OAuthProvider, accessToken string) (map[string]any, error) {
	var req *http.Request
	var err error
	switch p.UserInfoMethod {
	case UserInfoHeader:
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, p.UserInfoURL, nil)
		if err == nil {
			req.Header.Set("Authorization", "OAuth "+accessToken)
		}
	case UserInfoForm:
		form := url.Values{"client_id": {p.ClientID}, "access_token": {accessToken}}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, p.UserInfoURL, strings.NewReader(form.Encode()))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	default:
		return nil, fmt.Errorf("unknown userInfoMethod %q", p.UserInfoMethod)
	}
	if err != nil {
		return nil, fmt.Errorf("build user info request: %w", err)
	}
	var info map[string]any
	if err := s.do(req, &info); err != nil {
		return nil, fmt.Errorf("user info: %w", err)
	}
	return info, nil
}

// do отправляет запрос провайдеру и разбирает JSON-ответ, ответ не 2xx — ошибка.
func (s *OAuth) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderResponse))
	if err != nil {
		return fmt.Errorf("status %d: read body: %w", resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d: %s", resp.StatusCode, providerError(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("status %d: decode: %w", resp.StatusCode, err)
	}
	return nil
}

// providerError достаёт из ответа провайдера с ошибкой только поля error и error_description, чтобы в лог не попали данные владельца.
func providerError(body []byte) string {
	var e struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return "non-json body"
	}
	return e.Error + ": " + e.ErrorDescription
}

// valueAt возвращает строку по пути через точку, если её нет или это не строка — пустую.
func valueAt(data map[string]any, path string) string {
	if path == "" {
		return ""
	}
	var cur any = data
	for _, key := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = m[key]
	}
	s, _ := cur.(string)
	return s
}

// providerName убирает пробелы по краям имени от провайдера и обрезает его до длины колонки.
func providerName(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) > maxNameLen {
		r = r[:maxNameLen]
	}
	return strings.TrimSpace(string(r))
}

// randomString возвращает 32 случайных байта в base64url без паддинга.
func randomString() (string, error) {
	b := make([]byte, oauthRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// codeChallenge возвращает code_challenge метода S256 для code_verifier.
func codeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
