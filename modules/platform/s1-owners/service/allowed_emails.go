package service

import "strings"

// AllowedEmails — email, с которыми можно войти; пустой список пускает всех.
type AllowedEmails map[string]struct{}

func NewAllowedEmails(emails []string) AllowedEmails {
	allowed := AllowedEmails{}
	for _, e := range emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			allowed[e] = struct{}{}
		}
	}
	return allowed
}

// Allows отвечает, можно ли войти с email; email уже в нижнем регистре.
func (a AllowedEmails) Allows(email string) bool {
	if len(a) == 0 {
		return true
	}
	_, ok := a[email]
	return ok
}
