package app

import (
	"bytes"
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/s1-files/store/sqlc"
)

type fakeAccessQueries struct {
	accesssqlc.Querier
	role    string
	roleErr error
}

func (f fakeAccessQueries) GetUserRole(context.Context, uuid.UUID) (string, error) {
	return f.role, f.roleErr
}

func (f fakeAccessQueries) CanUserSeeService(_ context.Context, arg accesssqlc.CanUserSeeServiceParams) (bool, error) {
	return arg.ServiceID != foreignServiceID, nil
}

// panickingQueries паникует на любой запрос бизнес-кода, и ответ становится 500.
type panickingQueries struct {
	sqlc.Querier
}

type fakeQueries struct {
	sqlc.Querier
}

func (fakeQueries) DialogExists(context.Context, sqlc.DialogExistsParams) (bool, error) {
	return true, nil
}

func (fakeQueries) InsertFile(_ context.Context, arg sqlc.InsertFileParams) (sqlc.FilesFile, error) {
	return sqlc.FilesFile{ID: arg.ID, ServiceID: arg.ServiceID, DialogID: arg.DialogID, Kind: arg.Kind, MimeType: arg.MimeType, Size: arg.Size}, nil
}

func (fakeQueries) GetFile(_ context.Context, arg sqlc.GetFileParams) (sqlc.FilesFile, error) {
	return sqlc.FilesFile{ID: arg.ID, ServiceID: arg.ServiceID, MimeType: "text/plain", Size: 4}, nil
}

func (fakeQueries) ListFiles(context.Context, sqlc.ListFilesParams) ([]sqlc.FilesFile, error) {
	return []sqlc.FilesFile{{ID: uuid.New(), ServiceID: foreignServiceID}}, nil
}

func (fakeQueries) CountFiles(context.Context, sqlc.CountFilesParams) (int64, error) {
	return 1, nil
}

type fakeStorage struct {
	calls    int
	stored   []byte
	deadline time.Time
}

func (f *fakeStorage) Put(ctx context.Context, _ string, body io.Reader, _ string) (int64, error) {
	f.calls++
	f.deadline, _ = ctx.Deadline()
	b, err := io.ReadAll(body)
	f.stored = b
	return int64(len(b)), err
}

func (f *fakeStorage) Get(ctx context.Context, _ string) (io.ReadCloser, error) {
	f.calls++
	f.deadline, _ = ctx.Deadline()
	return io.NopCloser(bytes.NewReader([]byte("data"))), nil
}

func (f *fakeStorage) Delete(context.Context, string) error {
	f.calls++
	return nil
}

func (f *fakeStorage) Ping(context.Context) error { return nil }
