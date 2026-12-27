package oauth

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
)

const (
	randomBytes = 32
	// cookieAudience отличает JWT из cookie s1_oauth от токена владельца.
	cookieAudience    = "s1_oauth"
	accessDeniedError = "access_denied"
	maxResponseSize   = 1 << 20
)

var (
	ErrDenied  = errors.New("oauth: access denied")
	ErrNoEmail = errors.New("oauth: no email")
)

type Settings struct {
	Providers    Providers
	RedirectURI  string
	CookieSecret string
	CookieTTL    time.Duration
}

type Redirect struct {
	URL    string
	Cookie string
}

type Callback struct {
	Code             string
	State            string
	DeviceID         string
	Error            string
	ErrorDescription string
}

type Profile struct {
	Email     string
	FirstName string
	LastName  string
}

type Client struct {
	http     *http.Client
	settings Settings
}

func NewClient(hc *http.Client, settings Settings) *Client {
	return &Client{http: hc, settings: settings}
}

func (c *Client) BuildRedirect(provider string) (Redirect, error) {
	p, ok := c.settings.Providers[provider]
	if !ok {
		return Redirect{}, apperr.NotFound("provider not found")
	}
	state, err := randomString()
	if err != nil {
		return Redirect{}, err
	}
	verifier, err := randomString()
	if err != nil {
		return Redirect{}, err
	}
	cookie, err := c.signCookie(provider, state, verifier)
	if err != nil {
		return Redirect{}, err
	}
	u, err := url.Parse(p.AuthURL)
	if err != nil {
		return Redirect{}, fmt.Errorf("parse auth url: %w", err)
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", c.settings.RedirectURI)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	if p.Scope != "" {
		q.Set("scope", p.Scope)
	}
	u.RawQuery = q.Encode()
	return Redirect{URL: u.String(), Cookie: cookie}, nil
}

func (c *Client) FetchProfile(ctx context.Context, cookie string, cb Callback) (Profile, error) {
	if cookie == "" {
		return Profile{}, errors.New("oauth cookie missing")
	}
	claims, err := c.verifyCookie(cookie)
	if err != nil {
		return Profile{}, err
	}
	if cb.Error == accessDeniedError {
		return Profile{}, fmt.Errorf("%w: %s", ErrDenied, cb.ErrorDescription)
	}
	if cb.Error != "" {
		return Profile{}, fmt.Errorf("oauth provider %s error %s: %s", claims.Provider, cb.Error, cb.ErrorDescription)
	}
	if subtle.ConstantTimeCompare([]byte(cb.State), []byte(claims.State)) != 1 {
		return Profile{}, errors.New("oauth state mismatch")
	}
	p, ok := c.settings.Providers[claims.Provider]
	if !ok {
		return Profile{}, fmt.Errorf("oauth provider %s not configured", claims.Provider)
	}
	if cb.Code == "" {
		return Profile{}, errors.New("oauth code missing")
	}
	if p.TokenWithDeviceID && cb.DeviceID == "" {
		return Profile{}, errors.New("oauth device_id missing")
	}
	accessToken, err := c.exchangeCode(ctx, p, cb, claims.Verifier)
	if err != nil {
		return Profile{}, fmt.Errorf("oauth provider %s: %w", claims.Provider, err)
	}
	info, err := c.fetchUserInfo(ctx, p, accessToken)
	if err != nil {
		return Profile{}, fmt.Errorf("oauth provider %s: %w", claims.Provider, err)
	}
	email := strings.ToLower(strings.TrimSpace(valueAt(info, p.EmailPath)))
	if email == "" {
		return Profile{}, fmt.Errorf("%w from provider %s", ErrNoEmail, claims.Provider)
	}
	return Profile{
		Email:     email,
		FirstName: valueAt(info, p.FirstNamePath),
		LastName:  valueAt(info, p.LastNamePath),
	}, nil
}

type cookieClaims struct {
	jwt.RegisteredClaims
	Provider string `json:"provider"`
	State    string `json:"state"`
	Verifier string `json:"verifier"`
}

func (c *Client) signCookie(provider, state, verifier string) (string, error) {
	now := time.Now()
	cookie, err := jwt.NewWithClaims(jwt.SigningMethodHS256, cookieClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{cookieAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(c.settings.CookieTTL)),
		},
		Provider: provider,
		State:    state,
		Verifier: verifier,
	}).SignedString([]byte(c.settings.CookieSecret))
	if err != nil {
		return "", fmt.Errorf("sign oauth cookie: %w", err)
	}
	return cookie, nil
}

func (c *Client) verifyCookie(cookie string) (cookieClaims, error) {
	var claims cookieClaims
	_, err := jwt.ParseWithClaims(cookie, &claims, func(*jwt.Token) (any, error) { return []byte(c.settings.CookieSecret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithAudience(cookieAudience),
	)
	if err != nil {
		return cookieClaims{}, fmt.Errorf("parse oauth cookie: %w", err)
	}
	return claims, nil
}

func (c *Client) exchangeCode(ctx context.Context, p Provider, cb Callback, verifier string) (string, error) {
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
		form.Set("redirect_uri", c.settings.RedirectURI)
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
	if err := c.requestJSON(req, &body); err != nil {
		return "", fmt.Errorf("token: %w", err)
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("token: no access token, error %s: %s", body.Error, body.ErrorDescription)
	}
	return body.AccessToken, nil
}

func (c *Client) fetchUserInfo(ctx context.Context, p Provider, accessToken string) (map[string]any, error) {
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
	if err := c.requestJSON(req, &info); err != nil {
		return nil, fmt.Errorf("user info: %w", err)
	}
	return info, nil
}

func (c *Client) requestJSON(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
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

func randomString() (string, error) {
	b := make([]byte, randomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func codeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
