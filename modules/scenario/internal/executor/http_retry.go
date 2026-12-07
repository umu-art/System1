package executor

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

type httpRetry struct {
	MaxAttempts int  `json:"max_attempts"`
	DelayMS     *int `json:"delay_ms"`
}

func validateHTTPRetry(req *http.Request, retry httpRetry) error {
	if retry.MaxAttempts < 0 || retry.MaxAttempts > 5 {
		return errors.New("HTTP retry max_attempts must be between 1 and 5")
	}
	if retry.DelayMS != nil && (*retry.DelayMS < 0 || *retry.DelayMS > 5000) {
		return errors.New("HTTP retry delay_ms must be between 0 and 5000")
	}
	if retry.MaxAttempts > 1 {
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		default:
			if req.Header.Get("Idempotency-Key") == "" {
				return errors.New("HTTP retries for this method require an Idempotency-Key header")
			}
		}
	}
	return nil
}

func performHTTP(ctx context.Context, client *http.Client, req *http.Request, params httpParameters) (map[string]any, httpOutcome) {
	if err := validateHTTPRetry(req, params.Retry); err != nil {
		return emptyHTTPResult(), httpOutcome{port: "error", err: err}
	}
	timeout := params.TimeoutMS
	if timeout <= 0 || timeout > defaultHTTPTimeoutMS {
		timeout = defaultHTTPTimeoutMS
	}
	attempts := max(params.Retry.MaxAttempts, 1)
	delay := 250 * time.Millisecond
	if params.Retry.DelayMS != nil {
		delay = time.Duration(*params.Retry.DelayMS) * time.Millisecond
	}
	for attempt := 1; ; attempt++ {
		result := emptyHTTPResult()
		result["attempts"] = attempt
		attemptCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		current := req.Clone(attemptCtx)
		if attempt > 1 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				cancel()
				return result, httpOutcome{port: "error", err: errors.New("Could not replay HTTP body")}
			}
			current.Body = body
		}
		outcome := readHTTP(attemptCtx, client, current, params, result)
		cancel()
		if attempt >= attempts || !outcome.retryable || ctx.Err() != nil {
			return result, outcome
		}
		if err := waitHTTPRetry(ctx, max(delay, outcome.retryAfter)); err != nil {
			return result, httpIOError(ctx, err, "HTTP retry interrupted")
		}
	}
}

func waitHTTPRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func httpIOError(ctx context.Context, err error, summary string) httpOutcome {
	var networkError net.Error
	timeout := errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout())
	if timeout {
		return httpOutcome{port: "timeout", err: errors.New(summary + ": time limit exceeded"), retryable: true}
	}
	var opError *net.OpError
	return httpOutcome{port: "error", err: errors.New(summary),
		retryable: ctx.Err() == nil && (errors.As(err, &opError) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF))}
}

func transientHTTPStatus(status int) bool {
	switch status {
	case 408, 429, 500, 502, 503, 504:
		return true
	}
	return false
}

func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(date.Sub(now), 0)
	}
	return 0
}
