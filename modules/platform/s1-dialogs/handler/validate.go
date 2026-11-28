package handler

import (
	"fmt"
	"unicode/utf8"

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
