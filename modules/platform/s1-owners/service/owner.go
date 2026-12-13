package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-owners/store/sqlc"
)

const uniqueEmail = "uk_owners_email"

type Owner struct {
	tx       Tx
	q        sqlc.Querier
	channels Channels
}

func NewOwner(tx Tx, q sqlc.Querier, channels Channels) *Owner {
	return &Owner{tx: tx, q: q, channels: channels}
}

// Create регистрирует владельца.
func (s *Owner) Create(ctx context.Context, req ownersapi.CreateOwnerRequest) (ownersapi.OwnerDto, error) {
	row, err := s.q.CreateOwner(ctx, sqlc.CreateOwnerParams{
		FirstName: nullable(req.FirstName),
		LastName:  nullable(req.LastName),
		Email:     req.Email,
	})
	if name, ok := pg.UniqueViolation(err); ok && name == uniqueEmail {
		return ownersapi.OwnerDto{}, apperr.Wrap(apperr.KindConflict, "email already taken", err)
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("create owner: %w", pg.MapErr(err))
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

// Get возвращает неудалённого владельца.
func (s *Owner) Get(ctx context.Context, id uuid.UUID) (ownersapi.OwnerDto, error) {
	row, err := s.q.GetOwner(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("get owner: %w", err)
	}
	return ownerDto(row), nil
}

// Update заменяет имя и фамилию неудалённого владельца.
func (s *Owner) Update(ctx context.Context, id uuid.UUID, firstName, lastName string) (ownersapi.OwnerDto, error) {
	row, err := s.q.UpdateOwner(ctx, sqlc.UpdateOwnerParams{ID: id, FirstName: nullable(firstName), LastName: nullable(lastName)})
	if errors.Is(err, pgx.ErrNoRows) {
		return ownersapi.OwnerDto{}, apperr.NotFound("owner not found")
	}
	if err != nil {
		return ownersapi.OwnerDto{}, fmt.Errorf("update owner: %w", err)
	}
	return ownerDto(sqlc.GetOwnerRow(row)), nil
}

// Delete удаляет каналы всех сервисов владельца, затем в одной транзакции мягко удаляет владельца и его сервисы.
func (s *Owner) Delete(ctx context.Context, id uuid.UUID) error {
	serviceIDs, err := s.q.ListOwnerServiceIDs(ctx, id)
	if err != nil {
		return fmt.Errorf("list owner services: %w", err)
	}
	for _, serviceID := range serviceIDs {
		if err := s.channels.DeleteServiceChannels(ctx, serviceID); err != nil {
			return err
		}
	}
	return s.tx(ctx, func(q sqlc.Querier) error {
		n, err := q.RemoveOwner(ctx, id)
		if err != nil {
			return fmt.Errorf("remove owner: %w", err)
		}
		if n == 0 {
			return apperr.NotFound("owner not found")
		}
		if err := q.RemoveOwnerServices(ctx, id); err != nil {
			return fmt.Errorf("remove owner services: %w", err)
		}
		return nil
	})
}

// List возвращает страницу неудалённых владельцев, новые первыми.
func (s *Owner) List(ctx context.Context, page, size int32) (ownersapi.OwnerPageDto, error) {
	rows, err := s.q.ListOwners(ctx, sqlc.ListOwnersParams{
		Skip: int64(page) * int64(size),
		Size: size,
	})
	if err != nil {
		return ownersapi.OwnerPageDto{}, fmt.Errorf("list owners: %w", err)
	}
	total, err := s.q.CountOwners(ctx)
	if err != nil {
		return ownersapi.OwnerPageDto{}, fmt.Errorf("count owners: %w", err)
	}
	items := make([]ownersapi.OwnerDto, len(rows))
	for i, row := range rows {
		items[i] = ownerDto(sqlc.GetOwnerRow(row))
	}
	return ownersapi.OwnerPageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func ownerDto(row sqlc.GetOwnerRow) ownersapi.OwnerDto {
	return ownersapi.OwnerDto{
		Id:        row.ID.String(),
		FirstName: value(row.FirstName),
		LastName:  value(row.LastName),
		Email:     row.Email,
		Created:   row.Created,
	}
}

// value возвращает пустую строку вместо nil, пустые поля не попадают в JSON.
func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
