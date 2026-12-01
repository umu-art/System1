package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/pg"
	"system1/platform/s1-dialogs/store/sqlc"
)

type Client struct {
	q sqlc.Querier
}

func NewClient(q sqlc.Querier) *Client {
	return &Client{q: q}
}

func (s *Client) Get(ctx context.Context, clientID, serviceID uuid.UUID) (dialogsapi.ServiceClientDto, error) {
	row, err := s.q.GetServiceClient(ctx, sqlc.GetServiceClientParams{
		ClientID:  clientID,
		ServiceID: serviceID,
	})
	if err != nil {
		return dialogsapi.ServiceClientDto{}, fmt.Errorf("get service client: %w", pg.MapErr(err))
	}
	return serviceClientDto(row), nil
}

// List возвращает страницу клиентов сервиса, новые первыми; фильтр nil не ограничивает выборку.
func (s *Client) List(ctx context.Context, serviceID uuid.UUID, blocked, restricted *bool, page, size int32) (dialogsapi.ServiceClientPageDto, error) {
	rows, err := s.q.ListServiceClients(ctx, sqlc.ListServiceClientsParams{
		ServiceID:  serviceID,
		Blocked:    blocked,
		Restricted: restricted,
		Skip:       int64(page) * int64(size),
		Size:       size,
	})
	if err != nil {
		return dialogsapi.ServiceClientPageDto{}, fmt.Errorf("list service clients: %w", err)
	}
	total, err := s.q.CountServiceClients(ctx, sqlc.CountServiceClientsParams{
		ServiceID:  serviceID,
		Blocked:    blocked,
		Restricted: restricted,
	})
	if err != nil {
		return dialogsapi.ServiceClientPageDto{}, fmt.Errorf("count service clients: %w", err)
	}
	items := make([]dialogsapi.ServiceClientDto, len(rows))
	for i, row := range rows {
		items[i] = serviceClientDto(sqlc.GetServiceClientRow(row))
	}
	return dialogsapi.ServiceClientPageDto{Items: items, Page: page, Size: size, Total: int32(total)}, nil
}

func (s *Client) Create(ctx context.Context, req dialogsapi.CreateClientRequest) (dialogsapi.ClientDto, error) {
	row, err := s.q.CreateClient(ctx, sqlc.CreateClientParams{
		DisplayName: req.DisplayName,
		Language:    nullIfEmpty(req.Language),
		Phone:       nullIfEmpty(req.Phone),
		Email:       nullIfEmpty(req.Email),
	})
	if err != nil {
		return dialogsapi.ClientDto{}, fmt.Errorf("create client: %w", pg.MapErr(err))
	}
	return clientDto(row), nil
}

// Update заменяет данные клиента присланными, пустые необязательные поля становятся NULL.
func (s *Client) Update(ctx context.Context, id uuid.UUID, req dialogsapi.UpdateClientRequest) (dialogsapi.ClientDto, error) {
	row, err := s.q.UpdateClient(ctx, sqlc.UpdateClientParams{
		ID:          id,
		DisplayName: req.DisplayName,
		Language:    nullIfEmpty(req.Language),
		Phone:       nullIfEmpty(req.Phone),
		Email:       nullIfEmpty(req.Email),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return dialogsapi.ClientDto{}, apperr.Unprocessable("client not found")
	}
	if err != nil {
		return dialogsapi.ClientDto{}, fmt.Errorf("update client: %w", err)
	}
	return clientDto(row), nil
}

// SetBlocked блокирует или разблокирует клиента в сервисе, повторный вызов ничего не меняет.
func (s *Client) SetBlocked(ctx context.Context, clientID, serviceID uuid.UUID, blocked bool) (dialogsapi.ServiceClientDto, error) {
	n, err := s.q.SetServiceClientBlocked(ctx, sqlc.SetServiceClientBlockedParams{
		ServiceID: serviceID,
		ClientID:  clientID,
		Blocked:   blocked,
	})
	if err != nil {
		return dialogsapi.ServiceClientDto{}, fmt.Errorf("set service client blocked: %w", err)
	}
	if n == 0 {
		return dialogsapi.ServiceClientDto{}, apperr.Unprocessable("client is not a client of the service")
	}
	return s.Get(ctx, clientID, serviceID)
}

func clientDto(row sqlc.DialogsClient) dialogsapi.ClientDto {
	return dialogsapi.ClientDto{
		Id:          row.ID.String(),
		DisplayName: row.DisplayName,
		Language:    deref(row.Language),
		Phone:       deref(row.Phone),
		Email:       deref(row.Email),
		Created:     row.Created,
	}
}

func serviceClientDto(row sqlc.GetServiceClientRow) dialogsapi.ServiceClientDto {
	return dialogsapi.ServiceClientDto{
		ClientId:    row.ClientID.String(),
		ServiceId:   row.ServiceID.String(),
		DisplayName: row.DisplayName,
		Language:    deref(row.Language),
		Phone:       deref(row.Phone),
		Email:       deref(row.Email),
		Blocked:     row.Blocked,
		Restricted:  row.Restricted,
		Created:     row.Created,
	}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// nullIfEmpty превращает пустую строку в NULL.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
