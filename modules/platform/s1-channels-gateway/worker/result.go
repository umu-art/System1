package worker

import "time"

type outcome int

const (
	done outcome = iota + 1
	retry
	fail
	leaseLost
)

type Result struct {
	outcome outcome
	delay   time.Duration
}

func Done() Result { return Result{outcome: done} }

func RetryIn(delay time.Duration) Result { return Result{outcome: retry, delay: delay} }

func Failed() Result { return Result{outcome: fail} }
