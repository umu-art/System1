package app

import (
	"context"

	"github.com/google/uuid"

	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/s1-owners/store/sqlc"
)

// fakeQueries отвечает на проверки доступа «не видно» и записывает аргументы каждого запроса бизнес-кода.
type fakeQueries struct {
	sqlc.Querier
	role     string
	roleErr  error
	business []any
}

func (f *fakeQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, f.roleErr
}

func (f *fakeQueries) CanUserSeeOwner(context.Context, sqlc.CanUserSeeOwnerParams) (bool, error) {
	return false, nil
}

func (f *fakeQueries) CanUserSeeService(context.Context, accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return false, nil
}

func (f *fakeQueries) CreateOwner(_ context.Context, arg sqlc.CreateOwnerParams) (sqlc.CreateOwnerRow, error) {
	f.business = append(f.business, arg)
	return sqlc.CreateOwnerRow{}, nil
}

func (f *fakeQueries) GetOwner(_ context.Context, id uuid.UUID) (sqlc.GetOwnerRow, error) {
	f.business = append(f.business, id)
	return sqlc.GetOwnerRow{}, nil
}

func (f *fakeQueries) GetOwnerWithRole(_ context.Context, id uuid.UUID) (sqlc.GetOwnerWithRoleRow, error) {
	f.business = append(f.business, id)
	return sqlc.GetOwnerWithRoleRow{ID: id}, nil
}

func (f *fakeQueries) UpdateOwner(_ context.Context, arg sqlc.UpdateOwnerParams) (sqlc.UpdateOwnerRow, error) {
	f.business = append(f.business, arg)
	return sqlc.UpdateOwnerRow{ID: arg.ID}, nil
}

func (f *fakeQueries) RemoveOwner(_ context.Context, id uuid.UUID) (int64, error) {
	f.business = append(f.business, id)
	return 1, nil
}

func (f *fakeQueries) RemoveOwnerServices(_ context.Context, ownerID uuid.UUID) error {
	f.business = append(f.business, ownerID)
	return nil
}

func (f *fakeQueries) ListOwners(_ context.Context, arg sqlc.ListOwnersParams) ([]sqlc.ListOwnersRow, error) {
	f.business = append(f.business, arg)
	return nil, nil
}

func (f *fakeQueries) CountOwners(_ context.Context, arg sqlc.CountOwnersParams) (int64, error) {
	f.business = append(f.business, arg)
	return 0, nil
}

func (f *fakeQueries) CreateService(_ context.Context, arg sqlc.CreateServiceParams) (sqlc.OwnersService, error) {
	f.business = append(f.business, arg)
	return sqlc.OwnersService{}, nil
}

func (f *fakeQueries) GetService(_ context.Context, id uuid.UUID) (sqlc.OwnersService, error) {
	f.business = append(f.business, id)
	return sqlc.OwnersService{}, nil
}

func (f *fakeQueries) UpdateService(_ context.Context, arg sqlc.UpdateServiceParams) (sqlc.OwnersService, error) {
	f.business = append(f.business, arg)
	return sqlc.OwnersService{}, nil
}

func (f *fakeQueries) RemoveService(_ context.Context, id uuid.UUID) (int64, error) {
	f.business = append(f.business, id)
	return 1, nil
}

func (f *fakeQueries) ListServices(_ context.Context, arg sqlc.ListServicesParams) ([]sqlc.OwnersService, error) {
	f.business = append(f.business, arg)
	return nil, nil
}

func (f *fakeQueries) CountServices(_ context.Context, arg sqlc.CountServicesParams) (int64, error) {
	f.business = append(f.business, arg)
	return 0, nil
}
