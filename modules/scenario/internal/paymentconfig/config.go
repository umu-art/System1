package paymentconfig

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// InvoicePolicy limits one logical invoice, including requests and waits between attempts.
type InvoicePolicy struct {
	Timeout     time.Duration
	MaxAttempts int
	RetryDelay  time.Duration
}

func duration(name, fallback string) (time.Duration, error) {
	raw, ok := os.LookupEnv(name)
	if !ok {
		raw = fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return d, nil
}

func attempts(name string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return int(n), nil
}

func InvoiceTimeout() (time.Duration, error) { return duration("SALES_INVOICE_TIMEOUT", "10m") }

func Invoice() (InvoicePolicy, error) {
	var p InvoicePolicy
	var err error
	if p.Timeout, err = InvoiceTimeout(); err != nil {
		return p, err
	}
	if p.MaxAttempts, err = attempts("SALES_INVOICE_MAX_ATTEMPTS", 2); err != nil {
		return p, err
	}
	p.RetryDelay, err = duration("SALES_INVOICE_RETRY_DELAY", "250ms")
	return p, err
}

func WorkerAttempts() (int, error) { return attempts("SALES_WORKER_MAX_ATTEMPTS", 8) }

// WriteTimeout leaves time to persist the result and send the response after an invoice times out.
func WriteTimeout(invoiceTimeout time.Duration) time.Duration {
	const slack = 30 * time.Second
	if invoiceTimeout > time.Duration(1<<63-1)-slack {
		return invoiceTimeout
	}
	return invoiceTimeout + slack
}
