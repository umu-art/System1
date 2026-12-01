package handler

import (
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const (
	defaultPage     = 0
	defaultPageSize = 20
	maxPageSize     = 100
)

// pageParams читает необязательные page и size.
func pageParams(c echo.Context) (int32, int32, error) {
	page, err := httpx.QueryInt(c, "page", defaultPage, 0, math.MaxInt32)
	if err != nil {
		return 0, 0, err
	}
	size, err := httpx.QueryInt(c, "size", defaultPageSize, 1, maxPageSize)
	if err != nil {
		return 0, 0, err
	}
	return page, size, nil
}

type field struct {
	name  string
	value string
	max   int
}

// maxLen проверяет, что строки не длиннее столбцов в базе, длина считается в символах.
func maxLen(fields ...field) error {
	for _, f := range fields {
		if utf8.RuneCountInString(f.value) > f.max {
			return apperr.Invalid(fmt.Sprintf("%s must be at most %d characters", f.name, f.max))
		}
	}
	return nil
}

// parseUUID читает обязательное поле тела запроса в формате UUID.
func parseUUID(name, value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, apperr.Invalid(name + " is required")
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, apperr.Invalid(name + " must be a uuid")
	}
	return id, nil
}
