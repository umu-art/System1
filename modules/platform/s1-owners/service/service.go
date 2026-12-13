package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/store/sqlc"
)

type Service struct {
	q        sqlc.Querier
	channels Channels
}

func NewService(q sqlc.Querier, channels Channels) *Service {
	return &Service{q: q, channels: channels}
}

// Get возвращает неудалённый сервис, удалённый или несуществующий даёт apperr.NotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	row, err := s.q.GetService(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("get service: %w", err)
	}
	return serviceDto(row), nil
}

// Create создаёт сервис неудалённого владельца, пустое описание сохраняется как NULL.
func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, name, description string) (ownersapi.ServiceDto, error) {
	row, err := s.q.CreateService(ctx, sqlc.CreateServiceParams{
		OwnerID:     ownerID,
		Name:        name,
		Description: nullable(description),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.Unprocessable("owner not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("create service: %w", err)
	}
	return serviceDto(row), nil
}

// Update заменяет название и описание неудалённого сервиса, без описания оно становится NULL.
func (s *Service) Update(ctx context.Context, id uuid.UUID, name, description string) (ownersapi.ServiceDto, error) {
	row, err := s.q.UpdateService(ctx, sqlc.UpdateServiceParams{
		ID:          id,
		Name:        name,
		Description: nullable(description),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("update service: %w", err)
	}
	return serviceDto(row), nil
}

// Delete мягко удаляет неудалённый сервис.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.channels.DeleteServiceChannels(ctx, id); err != nil {
		return err
	}
	n, err := s.q.RemoveService(ctx, id)
	if err != nil {
		return fmt.Errorf("remove service: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("service not found")
	}
	return nil
}

// List возвращает страницу неудалённых сервисов, новые первыми; ownerID == nil — сервисы всех владельцев.
func (s *Service) List(ctx context.Context, ownerID *uuid.UUID, page, size int32) (ownersapi.ServicePageDto, error) {
	rows, err := s.q.ListServices(ctx, sqlc.ListServicesParams{
		OwnerID: ownerID,
		Skip:    int64(page) * int64(size),
		Size:    size,
	})
	if err != nil {
		return ownersapi.ServicePageDto{}, fmt.Errorf("list services: %w", err)
	}
	total, err := s.q.CountServices(ctx, ownerID)
	if err != nil {
		return ownersapi.ServicePageDto{}, fmt.Errorf("count services: %w", err)
	}
	items := make([]ownersapi.ServiceDto, len(rows))
	for i, row := range rows {
		items[i] = serviceDto(row)
	}
	return ownersapi.ServicePageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func serviceDto(row sqlc.OwnersService) ownersapi.ServiceDto {
	dto := ownersapi.ServiceDto{
		Id:      row.ID.String(),
		OwnerId: row.OwnerID.String(),
		Name:    row.Name,
		Created: row.Created,
	}
	if row.Description != nil {
		dto.Description = *row.Description
	}
	return dto
}

// nullable превращает пустую строку в NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
