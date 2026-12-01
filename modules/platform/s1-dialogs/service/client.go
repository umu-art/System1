package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	dialogsapi "s1_dialogs_api/models"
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
