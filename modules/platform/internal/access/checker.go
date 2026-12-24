package access

import "system1/platform/internal/access/sqlc"

type Checker struct {
	q sqlc.Querier
}

func NewChecker(q sqlc.Querier) *Checker {
	return &Checker{q: q}
}
