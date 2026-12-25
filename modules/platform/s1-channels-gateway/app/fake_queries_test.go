package app

import (
	"context"

	"github.com/google/uuid"

	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/s1-channels-gateway/store/sqlc"
)

// fakeQueries отвечает только на проверки доступа, любой запрос бизнес-кода паникует и становится 500.
type fakeQueries struct {
	sqlc.Querier
	role    string
	roleErr error
}

func (f *fakeQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, f.roleErr
}

func (f *fakeQueries) CanUserSeeService(_ context.Context, arg accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return arg.ServiceID != foreignServiceID, nil
}

func (f *fakeQueries) GetChannelServiceID(context.Context, uuid.UUID) (uuid.UUID, error) {
	return foreignServiceID, nil
}
