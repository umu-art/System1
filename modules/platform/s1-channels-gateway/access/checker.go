package access

import (
	sharedaccess "system1/platform/internal/access"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

type Checker struct {
	*sharedaccess.Checker
	q sqlc.Querier
}

func NewChecker(shared *sharedaccess.Checker, q sqlc.Querier) *Checker {
	return &Checker{Checker: shared, q: q}
}
