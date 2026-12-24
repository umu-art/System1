package app

import (
	"context"

	"github.com/google/uuid"

	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/s1-dialogs/store/sqlc"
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

func (f *fakeQueries) GetDialogByID(_ context.Context, id uuid.UUID) (sqlc.DialogsDialog, error) {
	return sqlc.DialogsDialog{ID: id, ServiceID: foreignServiceID}, nil
}

type fakePublisher struct{}

func (fakePublisher) Publish(context.Context, string, string, []byte) error {
	return nil
}
