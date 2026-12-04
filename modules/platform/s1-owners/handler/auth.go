package handler

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-owners/service"
)

const (
	tokenCookie = "s1_token"
	// ownerIDKey — ключ в echo.Context, под которым RequireOwner кладёт id владельца.
	ownerIDKey = "ownerID"
)

var codePattern = regexp.MustCompile(`^[0-9]{6}$`)

type Auth struct {
	svc      *service.Auth
	tokenTTL time.Duration
}

func NewAuth(svc *service.Auth, tokenTTL time.Duration) *Auth {
	return &Auth{svc: svc, tokenTTL: tokenTTL}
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

func (h *Auth) GetMe(c echo.Context) error {
	dto, err := h.svc.Me(c.Request().Context(), currentOwner(c))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto)
}

// RequireOwner пускает к маршрутам routes вида "GET /path" только с действующим токеном и кладёт id владельца в echo.Context.
func RequireOwner(tokens *service.Tokens, routes ...string) echo.MiddlewareFunc {
	protected := make(map[string]bool, len(routes))
	for _, r := range routes {
		protected[r] = true
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !protected[c.Request().Method+" "+c.Path()] {
				return next(c)
			}
			cookie, err := c.Cookie(tokenCookie)
			if err != nil || cookie.Value == "" {
				return apperr.Unauthenticated("token required")
			}
			id, err := tokens.Parse(cookie.Value)
			if err != nil {
				return apperr.Wrap(apperr.KindUnauthenticated, "invalid token", err)
			}
			c.Set(ownerIDKey, id)
			return next(c)
		}
	}
}

// currentOwner возвращает id владельца, которого пропустил RequireOwner.
func currentOwner(c echo.Context) uuid.UUID {
	id, _ := c.Get(ownerIDKey).(uuid.UUID)
	return id
}

func tokenCookieWith(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     tokenCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	}
}
