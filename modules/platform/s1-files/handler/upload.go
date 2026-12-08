package handler

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-files/service"
)

// uploadParams читает kind, mimeType и name из query, а содержимое файла — из тела запроса.
func uploadParams(c echo.Context) (service.Upload, error) {
	up := service.Upload{
		Kind:     filesapi.FileKind(c.QueryParam("kind")),
		MimeType: c.QueryParam("mimeType"),
		Name:     c.QueryParam("name"),
		Body:     c.Request().Body,
	}
	if err := checkKind(up.Kind); err != nil {
		return service.Upload{}, err
	}
	if up.MimeType == "" {
		return service.Upload{}, apperr.Invalid("mimeType is required")
	}
	if err := checkMeta(up.MimeType, up.Name); err != nil {
		return service.Upload{}, err
	}
	rc := http.NewResponseController(c.Response())
	// Срок ставится на соединение, ошибка бывает только у записи без соединения, как в тестах.
	up.SetReadDeadline = func(t time.Time) { _ = rc.SetReadDeadline(t) }
	return up, nil
}
