package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/store/sqlc"
)

const testStreamTimeout = time.Hour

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

type fakeStorage struct {
	stored   []byte
	deadline time.Time
}

func (f *fakeStorage) Put(ctx context.Context, _ string, body io.Reader, _ string) (int64, error) {
	f.deadline, _ = ctx.Deadline()
	b, err := io.ReadAll(body)
	f.stored = b
	return int64(len(b)), err
}

func (f *fakeStorage) Get(ctx context.Context, _ string) (io.ReadCloser, error) {
	f.deadline, _ = ctx.Deadline()
	return io.NopCloser(bytes.NewReader([]byte("data"))), nil
}

func (f *fakeStorage) Delete(context.Context, string) error { return nil }

func (f *fakeStorage) Ping(context.Context) error { return nil }

func newTestServer(storage *fakeStorage) *echo.Echo {
	cfg := Config{StreamTimeout: testStreamTimeout, MaxUploads: 1, UploadQueueTimeout: time.Second}
	db := database{queries: fakeQueries{}, ping: func(context.Context) error { return nil }}
	return newServer(cfg, testutil.DiscardLog(), db, storage)
}

func requireStreamDeadline(t *testing.T, storage *fakeStorage) {
	t.Helper()
	require.Greater(t, time.Until(storage.deadline), testStreamTimeout/2)
}

func TestInternalImportFile(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data"))
	}))
	t.Cleanup(source.Close)
	storage := &fakeStorage{}

	rec := testutil.Do(t, newTestServer(storage), http.MethodPost, "/internal/files/file/import", filesapi.ImportFileRequest{
		ServiceId: uuid.NewString(), DialogId: uuid.NewString(), Kind: filesapi.FILEKIND_DOCUMENT,
		Source: filesapi.FileSource{Url: source.URL},
	})

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, []byte("data"), storage.stored)
	requireStreamDeadline(t, storage)
}

func TestInternalUploadFileOverBodyLimit(t *testing.T) {
	storage := &fakeStorage{}
	body := bytes.Repeat([]byte("x"), 2<<20)
	target := "/internal/files/file/upload?kind=document&mimeType=text/plain&serviceId=" + uuid.NewString() + "&dialogId=" + uuid.NewString()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, bytes.NewReader(body))
	rec := httptest.NewRecorder()

	newTestServer(storage).ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, body, storage.stored)
	requireStreamDeadline(t, storage)
}

func TestInternalGetFileContent(t *testing.T) {
	storage := &fakeStorage{}
	target := "/internal/files/file/content?id=" + uuid.NewString() + "&serviceId=" + uuid.NewString()

	rec := testutil.Do(t, newTestServer(storage), http.MethodGet, target, nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "data", rec.Body.String())
	requireStreamDeadline(t, storage)
}
