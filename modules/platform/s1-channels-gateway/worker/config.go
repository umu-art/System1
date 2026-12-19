package worker

import (
	"errors"
	"time"
)

type Config struct {
	Name      string
	Workers   int
	Lease     time.Duration
	Heartbeat time.Duration
	Timeout   time.Duration
	Idle      time.Duration
	Backoff   Backoff
}

func (c Config) validate() error {
	switch {
	case c.Workers <= 0:
		return errors.New("workers must be positive")
	case c.Heartbeat <= 0 || c.Heartbeat >= c.Lease/2:
		return errors.New("heartbeat must be positive and less than half of lease")
	case c.Timeout <= 0 || c.Idle <= 0:
		return errors.New("timeout and idle must be positive")
	case c.Backoff.First <= 0 || c.Backoff.Max < c.Backoff.First:
		return errors.New("backoff first must be positive and not above max")
	}
	return nil
}
