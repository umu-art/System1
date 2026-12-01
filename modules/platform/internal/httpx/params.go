package httpx

import (
	"errors"
	"fmt"
	"strconv"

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

// QueryInt читает необязательный целый query-параметр в пределах [lo, hi], без параметра возвращает def.
func QueryInt(c echo.Context, name string, def, lo, hi int32) (int32, error) {
	v := c.QueryParam(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || int32(n) < lo || int32(n) > hi {
		return 0, apperr.Invalid(fmt.Sprintf("%s must be an integer from %d to %d", name, lo, hi))
	}
	return int32(n), nil
}

// QueryBool читает необязательный логический query-параметр, без параметра возвращает nil.
func QueryBool(c echo.Context, name string) (*bool, error) {
	v := c.QueryParam(name)
	if v == "" {
		return nil, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return nil, apperr.Invalid(name + " must be true or false")
	}
	return &b, nil
}

// BindJSON разбирает JSON-тело запроса в v, подробности ошибки разбора попадают только в лог.
func BindJSON(c echo.Context, v any) error {
	if err := (&echo.DefaultBinder{}).BindBody(c, v); err != nil {
		return apperr.Wrap(apperr.KindInvalid, "invalid request body", errors.New(err.Error()))
	}
	return nil
}
