package sales

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	owners "s1_owners_api/models"
	"system1/scenario/internal/workflowhttp"
)

func (s *Server) readOwners(ctx context.Context, path string, cookie *http.Cookie, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.ownersURL+path, nil)
	if err != nil {
		return err
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return echo.NewHTTPError(503, "Сервис владельцев недоступен").SetInternal(
			&upstreamError{dependency: "s1-owners", reason: workflowhttp.TransportFailure(err)})
	}
	defer resp.Body.Close()
	failure := &upstreamError{dependency: "s1-owners", status: resp.StatusCode, reason: "http_status"}
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst); err == nil {
			return nil
		}
		failure.reason = "invalid_response"
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return echo.NewHTTPError(resp.StatusCode).SetInternal(failure)
	}
	return echo.NewHTTPError(503, "Не удалось получить данные владельца").SetInternal(failure)
}

func (s *Server) authCookieName() string {
	if s.authCookie != "" {
		return s.authCookie
	}
	return "s1_token"
}

func (s *Server) owner(c echo.Context) (string, error) {
	cookie, err := c.Cookie(s.authCookieName())
	if err != nil {
		return "", echo.NewHTTPError(401)
	}
	var session owners.OwnerContextDto
	if err = s.readOwners(c.Request().Context(), "/api/owners/context", cookie, &session); err != nil {
		return "", err
	}
	return responseOwnerID(session.OwnerId)
}

func responseOwnerID(raw string) (string, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return "", echo.NewHTTPError(503, "Некорректный ответ s1-owners")
	}
	return id.String(), nil
}

func (s *Server) serviceOwner(ctx context.Context, id string, cookie *http.Cookie) (string, error) {
	serviceID, err := uuid.Parse(id)
	if err != nil || serviceID == uuid.Nil {
		return "", echo.NewHTTPError(400, "Некорректный serviceId")
	}
	var service owners.ServiceDto
	if err := s.readOwners(ctx, "/api/owners/service?id="+url.QueryEscape(serviceID.String()), cookie, &service); err != nil {
		return "", err
	}
	if service.Id != serviceID.String() {
		return "", echo.NewHTTPError(503, "Некорректный ответ s1-owners")
	}
	return responseOwnerID(service.OwnerId)
}

func (s *Server) checkServiceOwner(c echo.Context, id, owner string) error {
	cookie, err := c.Cookie(s.authCookieName())
	if err != nil {
		return echo.NewHTTPError(401)
	}
	current, err := s.serviceOwner(c.Request().Context(), id, cookie)
	if err != nil {
		return err
	}
	if current != owner {
		return echo.NewHTTPError(404, "Сервис не найден")
	}
	return nil
}
