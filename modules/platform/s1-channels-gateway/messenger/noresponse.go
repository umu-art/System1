package messenger

import (
	"errors"
	"fmt"
	"net"
	"net/url"
)

type NoResponseError struct {
	err error
}

func NoResponse(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &NoResponseError{err: err}
}

func (e *NoResponseError) Error() string { return e.err.Error() }

func (e *NoResponseError) Unwrap() error { return e.err }

func NotSent(err error) bool {
	var nr *NoResponseError
	var oe *net.OpError
	return errors.As(err, &nr) && errors.As(nr.err, &oe) && oe.Op == "dial"
}

func MaybeSent(err error) error {
	if errors.As(err, new(*NoResponseError)) && !NotSent(err) {
		return fmt.Errorf("%w: %w", ErrMaybeSent, err)
	}
	return err
}
