package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/messenger"
	"system1/platform/s1-channels-gateway/store/sqlc"
	"system1/platform/s1-channels-gateway/worker"
)

const (
	sendFirstDelay    = time.Second
	sendAttempts      = 5
	firstSendDeadline = 30 * time.Second
	reportRetryDelay  = 5 * time.Second
)

func stopPermanent(err error) error {
	if permanent(err) {
		return worker.Stop(err)
	}
	return err
}

func permanent(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var me *messenger.Error
	if errors.As(err, &me) {
		return permanentStatus(me.Status)
	}
	_, ok := apperr.As(err)
	return ok
}

func permanentStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	case http.StatusNotImplemented:
		return true
	}
	return status >= http.StatusBadRequest && status < http.StatusInternalServerError
}

func sendDelay(row sqlc.ClaimOutboxRow, err error) (time.Duration, bool) {
	if permanent(err) || errors.Is(err, messenger.ErrMaybeSent) || row.Attempts+1 >= sendAttempts {
		return 0, false
	}
	delay := sendFirstDelay << row.Attempts
	var me *messenger.Error
	if errors.As(err, &me) {
		delay = max(delay, me.RetryAfter)
	}
	return delay, true
}
