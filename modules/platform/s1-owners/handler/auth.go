package handler

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/auth"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/oauth"
	"system1/platform/s1-owners/service"
)

const (
	oauthCookie = "s1_oauth"
	// oauthCookiePath — общий префикс начала и завершения входа через провайдера.
	oauthCookiePath = "/api/owners/oauth"
	dashboardPath   = "/dashboard"
	loginPagePath   = "/login"
)

var codePattern = regexp.MustCompile(`^[0-9]{6}$`)

type Auth struct {
	login          *service.Login
	oauthLogin     *service.OAuthLogin
	profile        *service.Profile
	tokenTTL       time.Duration
	oauthCookieTTL time.Duration
}

func NewAuth(login *service.Login, oauthLogin *service.OAuthLogin, profile *service.Profile, tokenTTL, oauthCookieTTL time.Duration) *Auth {
	return &Auth{login: login, oauthLogin: oauthLogin, profile: profile, tokenTTL: tokenTTL, oauthCookieTTL: oauthCookieTTL}
}

func (h *Auth) SendCode(c echo.Context) error {
	var req ownersapi.SendCodeRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	if err := checkEmail(req.Email); err != nil {
		return err
	}
	if err := h.login.SendCode(c.Request().Context(), strings.ToLower(req.Email)); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *Auth) Login(c echo.Context) error {
	var req ownersapi.LoginRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	if err := checkEmail(req.Email); err != nil {
		return err
	}
	if !codePattern.MatchString(req.Code) {
		return apperr.Invalid("code must be 6 digits")
	}
	dto, token, err := h.login.SignInWithCode(c.Request().Context(), strings.ToLower(req.Email), req.Code)
	if err != nil {
		return err
	}
	c.SetCookie(tokenCookieWith(token, int(h.tokenTTL.Seconds())))
	return c.JSON(http.StatusOK, dto)
}

func (h *Auth) Logout(c echo.Context) error {
	// Отрицательный MaxAge даёт в заголовке Max-Age=0.
	c.SetCookie(tokenCookieWith("", -1))
	return c.NoContent(http.StatusNoContent)
}

func (h *Auth) StartOAuth(c echo.Context) error {
	redirect, err := h.oauthLogin.BuildRedirect(c.Param("provider"))
	if err != nil {
		return err
	}
	c.SetCookie(oauthCookieWith(redirect.Cookie, int(h.oauthCookieTTL.Seconds())))
	return c.Redirect(http.StatusFound, redirect.URL)
}

func (h *Auth) FinishOAuth(c echo.Context) error {
	var cookie string
	if ck, err := c.Cookie(oauthCookie); err == nil {
		cookie = ck.Value
	}
	c.SetCookie(oauthCookieWith("", -1))
	token, err := h.oauthLogin.SignIn(c.Request().Context(), cookie, oauth.Callback{
		Code:             c.QueryParam("code"),
		State:            c.QueryParam("state"),
		DeviceID:         c.QueryParam("device_id"),
		Error:            c.QueryParam("error"),
		ErrorDescription: c.QueryParam("error_description"),
	})
	if err != nil {
		// Ответ уже отправлен, ошибку возвращаем только для строки лога запроса.
		_ = c.Redirect(http.StatusFound, loginPagePath+"?error="+oauthErrorReason(err))
		return err
	}
	c.SetCookie(tokenCookieWith(token, int(h.tokenTTL.Seconds())))
	return c.Redirect(http.StatusFound, dashboardPath)
}

func oauthErrorReason(err error) string {
	switch {
	case errors.Is(err, oauth.ErrDenied):
		return "denied"
	case errors.Is(err, oauth.ErrNoEmail):
		return "no_email"
	case errors.Is(err, service.ErrEmailNotAllowed):
		return "not_allowed"
	default:
		return "failed"
	}
}

func (h *Auth) GetMe(c echo.Context) error {
	dto, err := h.profile.Get(c.Request().Context(), auth.CurrentUser(c).ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *Auth) UpdateMe(c echo.Context) error {
	var req ownersapi.UpdateMeRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	firstName, err := parseName("firstName", req.FirstName)
	if err != nil {
		return err
	}
	lastName, err := parseName("lastName", req.LastName)
	if err != nil {
		return err
	}
	dto, err := h.profile.Update(c.Request().Context(), auth.CurrentUser(c).ID, firstName, lastName)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

func tokenCookieWith(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     auth.CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	}
}

// oauthCookieWith собирает cookie s1_oauth, SameSite=Lax нужен, чтобы она пришла при возврате браузера от провайдера.
func oauthCookieWith(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     oauthCookie,
		Value:    value,
		Path:     oauthCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}
