package main

import (
	"os"
	"testing"

	"github.com/caarlos0/env/v11"
	"github.com/stretchr/testify/require"

	"system1/platform/s1-channels-gateway/messenger"
)

func setRequiredEnv(t *testing.T) {
	for k, v := range map[string]string{
		"DATABASE_URL":          "postgres://localhost/db",
		"DIALOGS_URL":           "http://dialogs",
		"FILES_URL":             "http://files",
		"RABBITMQ_URL":          "amqp://localhost",
		"CHANNEL_TOKEN_KEY":     "key",
		"JWT_PUBLIC_KEY":        "key",
		"INBOX_WORKERS":         "1",
		"OUTBOX_WORKERS":        "1",
		"PUBLIC_DOMAIN":         "gateway.test",
		"TELEGRAM_RECEIVE_MODE": "polling",
		"MAX_RECEIVE_MODE":      "webhook",
	} {
		t.Setenv(k, v)
	}
}

func TestConfigReceiveModes(t *testing.T) {
	setRequiredEnv(t)
	cfg, err := env.ParseAs[Config]()
	require.NoError(t, err)
	require.Equal(t, messenger.ReceivePolling, cfg.TelegramReceiveMode)
	require.Equal(t, messenger.ReceiveWebhook, cfg.MaxReceiveMode)
}

func TestConfigRejectsUnknownReceiveMode(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("MAX_RECEIVE_MODE", "poll")
	_, err := env.ParseAs[Config]()
	require.Error(t, err)
}

func TestConfigRejectsEmptyReceiveMode(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TELEGRAM_RECEIVE_MODE", "")
	_, err := env.ParseAs[Config]()
	require.Error(t, err)
}

func TestConfigRequiresReceiveMode(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TELEGRAM_RECEIVE_MODE", "")
	require.NoError(t, os.Unsetenv("TELEGRAM_RECEIVE_MODE"))
	_, err := env.ParseAs[Config]()
	require.Error(t, err)
}
