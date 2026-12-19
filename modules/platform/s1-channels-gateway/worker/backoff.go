package worker

import "time"

func Backoff(attempts int, first, ceiling time.Duration) time.Duration {
	delay := first
	for range attempts {
		if delay >= ceiling/2 {
			return ceiling
		}
		delay *= 2
	}
	return min(delay, ceiling)
}
