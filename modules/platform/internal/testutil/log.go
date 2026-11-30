package testutil

import "log/slog"

// DiscardLog возвращает логгер, который ничего не пишет.
func DiscardLog() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}
