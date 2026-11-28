package handler

import (
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"

	"system1/platform/internal/apperr"
)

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
