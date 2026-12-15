package service

import (
	"strings"

	"system1/platform/internal/apperr"
)

// ErrEmailNotAllowed — с этим email нельзя зарегистрироваться или войти.
var ErrEmailNotAllowed = apperr.Forbidden("registration is restricted")

// AllowedEmails — список email для регистрации и входа. Пустой список пускает всех.
type AllowedEmails map[string]struct{}

func NewAllowedEmails(emails []string) AllowedEmails {
	allowed := AllowedEmails{}
	for _, e := range emails {
		if e = normalizeEmail(e); e != "" {
			allowed[e] = struct{}{}
		}
	}
	return allowed
}

func (a AllowedEmails) Check(email string) error {
	if len(a) == 0 {
		return nil
	}
	if _, ok := a[normalizeEmail(email)]; !ok {
		return ErrEmailNotAllowed
	}
	return nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
