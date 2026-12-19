package worker

import "time"

type Backoff struct {
	First time.Duration
	Max   time.Duration
	For   time.Duration
}

func (b Backoff) Next(attempts int) (time.Duration, bool) {
	next, waited := b.First, time.Duration(0)
	for range attempts {
		waited += next
		next = min(2*next, b.Max)
	}
	return next, waited < b.For
}

type StopError struct {
	Err error
}

func Stop(err error) error { return &StopError{Err: err} }

func (e *StopError) Error() string { return e.Err.Error() }

func (e *StopError) Unwrap() error { return e.Err }

type RetryAfterError struct {
	Err   error
	Delay time.Duration
}

func RetryAfter(err error, d time.Duration) error { return &RetryAfterError{Err: err, Delay: d} }

func (e *RetryAfterError) Error() string { return e.Err.Error() }

func (e *RetryAfterError) Unwrap() error { return e.Err }
