package service

import (
	"context"

	"github.com/google/uuid"

	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/telegram"
)

// Inbound обрабатывает события, полученные от платформы.
type Inbound struct{}

func NewInbound() *Inbound {
	return &Inbound{}
}

// Handle пока не реализован: событие остаётся неподтверждённым в Telegram и придёт снова.
func (s *Inbound) Handle(_ context.Context, _ uuid.UUID, _ telegram.Update) error {
	return apperr.NotImplemented()
}
