package service

import (
	"context"

	"github.com/google/uuid"

	ownersapi "s1_owners_api/models"
)

// Owners — сервис владельцев, через него шлюз узнаёт, что сервис существует.
type Owners interface {
	GetService(ctx context.Context, id uuid.UUID) (ownersapi.ServiceDto, error)
}
