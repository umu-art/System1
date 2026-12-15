package service

import (
	"strings"

	"system1/platform/internal/apperr"
)

// ErrEmailNotAllowed — email нет в списке тех, кому можно войти.
var ErrEmailNotAllowed = apperr.Forbidden("registration is restricted")

// AllowedEmails — email, с которыми можно войти; пустой список пускает всех.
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

// Allows отвечает, можно ли войти с email.
func (a AllowedEmails) Allows(email string) bool {
	if len(a) == 0 {
		return true
	}
	_, ok := a[normalizeEmail(email)]
	return ok
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
