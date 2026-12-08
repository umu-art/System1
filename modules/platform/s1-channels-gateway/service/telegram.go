package service

import (
	"context"

	"system1/platform/s1-channels-gateway/telegram"
)

// Telegram — вызовы Bot API, которые нужны шлюзу.
type Telegram interface {
	GetMe(ctx context.Context, token string) (telegram.Bot, error)
	DeleteWebhook(ctx context.Context, token string) error
	GetUpdates(ctx context.Context, token string, offset int64) ([]telegram.Update, error)
	SendMessage(ctx context.Context, token string, chatID int64, text string) (int64, error)
	FileURL(ctx context.Context, token, fileID string) (string, error)
	SendFile(ctx context.Context, token string, chatID int64, f telegram.OutFile, caption string) (int64, error)
}
