package service

import (
	"context"

	"github.com/google/uuid"
)

type Channels interface {
	DeleteServiceChannels(ctx context.Context, serviceID uuid.UUID) error
}
