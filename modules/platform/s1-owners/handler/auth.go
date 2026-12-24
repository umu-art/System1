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
	svc            *service.Auth
	oauth          *service.OAuth
	tokenTTL       time.Duration
	oauthCookieTTL time.Duration
}

func NewAuth(svc *service.Auth, oauth *service.OAuth, tokenTTL, oauthCookieTTL time.Duration) *Auth {
	return &Auth{svc: svc, oauth: oauth, tokenTTL: tokenTTL, oauthCookieTTL: oauthCookieTTL}
}

func (h *Auth) SendCode(c echo.Context) error {
	var req ownersapi.SendCodeRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		return err
	}
	if err := checkEmail(req.Email); err != nil {
		return err
	}
	if err := h.svc.SendCode(c.Request().Context(), strings.ToLower(req.Email)); err != nil {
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
	dto, token, err := h.svc.Login(c.Request().Context(), strings.ToLower(req.Email), req.Code)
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
	start, err := h.oauth.Start(c.Param("provider"))
	if err != nil {
		return err
	}
	c.SetCookie(oauthCookieWith(start.Cookie, int(h.oauthCookieTTL.Seconds())))
	return c.Redirect(http.StatusFound, start.URL)
}

func (h *Auth) FinishOAuth(c echo.Context) error {
	var cookie string
	if ck, err := c.Cookie(oauthCookie); err == nil {
		cookie = ck.Value
	}
	c.SetCookie(oauthCookieWith("", -1))
	token, err := h.oauth.Finish(c.Request().Context(), cookie, service.OAuthCallback{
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

// oauthErrorReason переводит ошибку входа через провайдера в причину, которую показывает страница входа.
func oauthErrorReason(err error) string {
	switch {
	case errors.Is(err, service.ErrOAuthDenied):
		return "denied"
	case errors.Is(err, service.ErrOAuthNoEmail):
		return "no_email"
	case errors.Is(err, service.ErrEmailNotAllowed):
		return "not_allowed"
	default:
		return "failed"
	}
}

func (h *Auth) GetMe(c echo.Context) error {
	dto, err := h.svc.Me(c.Request().Context(), auth.UserID(c))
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
	dto, err := h.svc.UpdateMe(c.Request().Context(), auth.UserID(c), firstName, lastName)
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
