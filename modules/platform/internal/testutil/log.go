package testutil

import "log/slog"

func DiscardLog() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
