package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-owners/access"
	"system1/platform/s1-owners/store/sqlc"
)

type Service struct {
	q     sqlc.Querier
	users *access.Users
}

func NewService(q sqlc.Querier, users *access.Users) *Service {
	return &Service{q: q, users: users}
}

func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (ownersapi.ServiceDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.ServiceDto{}, err
	}
	row, err := s.q.GetService(ctx, sqlc.GetServiceParams{
		ID:                id,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("get service: %w", err)
	}
	return serviceDto(row), nil
}

func (s *Service) Create(ctx context.Context, userID, ownerID uuid.UUID, name, description string) (ownersapi.ServiceDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.ServiceDto{}, err
	}
	row, err := s.q.CreateService(ctx, sqlc.CreateServiceParams{
		OwnerID:           ownerID,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
		Name:              name,
		Description:       nullable(description),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.Unprocessable("owner not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("create service: %w", err)
	}
	return serviceDto(row), nil
}

func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, name, description string) (ownersapi.ServiceDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.ServiceDto{}, err
	}
	row, err := s.q.UpdateService(ctx, sqlc.UpdateServiceParams{
		ID:                id,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
		Name:              name,
		Description:       nullable(description),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	if err != nil {
		return ownersapi.ServiceDto{}, fmt.Errorf("update service: %w", err)
	}
	return serviceDto(row), nil
}

func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return err
	}
	n, err := s.q.RemoveService(ctx, sqlc.RemoveServiceParams{
		ID:                id,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
	})
	if err != nil {
		return fmt.Errorf("remove service: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("service not found")
	}
	return nil
}

func (s *Service) List(ctx context.Context, userID uuid.UUID, ownerID *uuid.UUID, page, size int32) (ownersapi.ServicePageDto, error) {
	user, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return ownersapi.ServicePageDto{}, err
	}
	if ownerID != nil {
		visible, err := s.q.CanUserSeeOwnerServices(ctx, sqlc.CanUserSeeOwnerServicesParams{
			OwnerID:           *ownerID,
			UserID:            user.ID,
			CanSeeAllServices: user.CanSeeAllServices(),
		})
		if err != nil {
			return ownersapi.ServicePageDto{}, fmt.Errorf("check owner services access: %w", err)
		}
		if !visible {
			return ownersapi.ServicePageDto{}, apperr.NotFound("owner not found")
		}
	}
	rows, err := s.q.ListServices(ctx, sqlc.ListServicesParams{
		OwnerID:           ownerID,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
		Skip:              int64(page) * int64(size),
		Size:              size,
	})
	if err != nil {
		return ownersapi.ServicePageDto{}, fmt.Errorf("list services: %w", err)
	}
	total, err := s.q.CountServices(ctx, sqlc.CountServicesParams{
		OwnerID:           ownerID,
		UserID:            user.ID,
		CanSeeAllServices: user.CanSeeAllServices(),
	})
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
