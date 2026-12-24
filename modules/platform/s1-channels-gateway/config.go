package main

import "system1/platform/s1-channels-gateway/messenger"

type Config struct {
	Port        string `env:"PORT" envDefault:"8080"`
	Env         string `env:"S1_ENV" envDefault:"local"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	DatabaseURL string `env:"DATABASE_URL,required"`
	DialogsURL  string `env:"DIALOGS_URL,required"`
	FilesURL    string `env:"FILES_URL,required"`
	RabbitMQURL string `env:"RABBITMQ_URL,required"`
	// TokenKey — ключ шифрования токенов ботов, 32 байта в base64.
	TokenKey string `env:"CHANNEL_TOKEN_KEY,required"`
	// JWTPublicKey — ключ проверки токенов пользователей, 32 байта в base64.
	JWTPublicKey  string `env:"JWT_PUBLIC_KEY,required"`
	InboxWorkers  int    `env:"INBOX_WORKERS,required"`
	OutboxWorkers int    `env:"OUTBOX_WORKERS,required"`
	// PublicDomain — домен, по которому платформы присылают обновления шлюзу.
	PublicDomain        string                `env:"PUBLIC_DOMAIN,required"`
	TelegramReceiveMode messenger.ReceiveMode `env:"TELEGRAM_RECEIVE_MODE,required,notEmpty"`
	MaxReceiveMode      messenger.ReceiveMode `env:"MAX_RECEIVE_MODE,required,notEmpty"`
}
