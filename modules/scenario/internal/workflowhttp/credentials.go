package workflowhttp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/labstack/echo/v4"
	owners "s1_owners_api/models"
)

func CredentialBox(env string) (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv(env))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%s must contain a base64 encoded 32-byte key", env)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

var ownerHTTPClient = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func AuthenticatedOwner(r *http.Request) (string, error) {
	cookie, err := r.Cookie(Env("AUTH_COOKIE_NAME", "s1_token"))
	if err != nil {
		return "", echo.NewHTTPError(http.StatusUnauthorized)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		Env("OWNERS_URL", "http://s1-owners")+"/api/owners/context", nil)
	if err != nil {
		return "", echo.NewHTTPError(http.StatusServiceUnavailable, "Сервис владельцев недоступен")
	}
	req.AddCookie(cookie)
	res, err := ownerHTTPClient.Do(req)
	if err != nil {
		return "", echo.NewHTTPError(http.StatusServiceUnavailable, "Сервис владельцев недоступен")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return "", echo.NewHTTPError(res.StatusCode)
	}
	if res.StatusCode == http.StatusOK {
		var session owners.OwnerContextDto
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&session) == nil {
			if owner, err := UUID(session.OwnerId, "ownerId"); err == nil {
				return owner, nil
			}
		}
	}
	return "", echo.NewHTTPError(http.StatusServiceUnavailable, "Не удалось получить данные владельца")
}

type ownerRequestKey struct{}

func WithOwnerRequest(request *http.Request) context.Context {
	return context.WithValue(request.Context(), ownerRequestKey{}, request)
}

func RequireGraphOwner(ctx context.Context) error {
	request, ok := ctx.Value(ownerRequestKey{}).(*http.Request)
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized)
	}
	owner, err := AuthenticatedOwner(request)
	if err != nil {
		return err
	}
	if owner != TemporaryUserID(ctx) {
		return echo.NewHTTPError(http.StatusNotFound, "Workflow not found")
	}
	return nil
}

func HasHTTPSecret(raw json.RawMessage) bool {
	var value any
	return json.Unmarshal(raw, &value) == nil && hasHTTPSecret(value)
}

func hasHTTPSecret(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			if key == "$secret" || hasHTTPSecret(child) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if hasHTTPSecret(child) {
				return true
			}
		}
	}
	return false
}
