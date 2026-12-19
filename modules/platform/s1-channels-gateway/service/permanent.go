package service

import (
	"context"
	"errors"
	"net/http"

	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/messenger"
)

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
