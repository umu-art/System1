package httpx

import (
	"errors"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/apperr"
)

// QueryUUID читает обязательный query-параметр в формате UUID.
func QueryUUID(c echo.Context, name string) (uuid.UUID, error) {
	v := c.QueryParam(name)
	if v == "" {
		return uuid.Nil, apperr.Invalid(name + " is required")
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return uuid.Nil, apperr.Invalid(name + " must be a uuid")
	}
	return id, nil
}

// BindJSON разбирает JSON-тело запроса в v, подробности ошибки разбора попадают только в лог.
func BindJSON(c echo.Context, v any) error {
	if err := (&echo.DefaultBinder{}).BindBody(c, v); err != nil {
		return apperr.Wrap(apperr.KindInvalid, "invalid request body", errors.New(err.Error()))
	}
	return nil
}
