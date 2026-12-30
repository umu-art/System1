package executor

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"system1/scenario/internal/workflowhttp"
)

const httpLimitEnv = "WORKFLOW_HTTP_REQUESTS_PER_MINUTE"

var (
	errHTTPQuotaExceeded    = errors.New("Workflow HTTP request limit exceeded")
	errHTTPQuotaUnavailable = errors.New("Workflow HTTP request limit unavailable")
)

func HTTPRequestsPerMinute() (int, error) {
	n, err := strconv.ParseInt(workflowhttp.Env(httpLimitEnv, "600"), 10, 32)
	if err != nil || n <= 0 {
		return 0, errors.New(httpLimitEnv + " must be a positive integer")
	}
	return int(n), nil
}

type reserveHTTPAttempt func(context.Context) error

func serviceHTTPBudget(db *pgxpool.Pool, serviceID string) reserveHTTPAttempt {
	limit, configErr := HTTPRequestsPerMinute()
	return func(ctx context.Context) error {
		if configErr != nil {
			return configErr
		}
		// Commit before contacting the provider. A late statement must not reopen an older minute.
		tag, err := db.Exec(ctx, `INSERT INTO workflow.http_limits AS q (service_id, window_start, attempts)
			VALUES ($1, date_trunc('minute', statement_timestamp()), 1)
			ON CONFLICT (service_id) DO UPDATE
			SET window_start = excluded.window_start,
			    attempts = CASE WHEN q.window_start < excluded.window_start THEN 1 ELSE q.attempts + 1 END
			WHERE q.window_start < excluded.window_start
			   OR (q.window_start = excluded.window_start AND q.attempts < $2)`, serviceID, limit)
		if err != nil {
			return errHTTPQuotaUnavailable
		}
		if tag.RowsAffected() == 0 {
			return errHTTPQuotaExceeded
		}
		return nil
	}
}
