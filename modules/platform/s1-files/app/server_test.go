package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	accesssqlc "system1/platform/internal/access/sqlc"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/store/sqlc"
)

const testStreamTimeout = time.Hour

func newTestServer(t *testing.T, queries sqlc.Querier, accessQueries accesssqlc.Querier, storage *fakeStorage) (*echo.Echo, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	cfg := Config{StreamTimeout: testStreamTimeout, MaxUploads: 1, UploadQueueTimeout: time.Second}
	db := database{queries: queries, accessQueries: accessQueries, ping: func(context.Context) error { return nil }}
	return newServer(cfg, testutil.DiscardLog(), db, publicKey, storage), privateKey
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
	e, _ := newTestServer(t, fakeQueries{}, fakeAccessQueries{}, storage)

	rec := testutil.Do(t, e, http.MethodPost, "/internal/files/file/import", filesapi.ImportFileRequest{
		ServiceId: uuid.NewString(), DialogId: uuid.NewString(), Kind: filesapi.FILEKIND_DOCUMENT,
		Source: filesapi.FileSource{Url: source.URL},
	})

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, []byte("data"), storage.stored)
	requireStreamDeadline(t, storage)
}

func TestInternalUploadFileOverBodyLimit(t *testing.T) {
	storage := &fakeStorage{}
	e, _ := newTestServer(t, fakeQueries{}, fakeAccessQueries{}, storage)
	body := bytes.Repeat([]byte("x"), 2<<20)
	target := "/internal/files/file/upload?kind=document&mimeType=text/plain&serviceId=" + uuid.NewString() + "&dialogId=" + uuid.NewString()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, bytes.NewReader(body))
	rec := httptest.NewRecorder()

	e.ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.Equal(t, body, storage.stored)
	requireStreamDeadline(t, storage)
}

func TestInternalGetFileContent(t *testing.T) {
	storage := &fakeStorage{}
	e, _ := newTestServer(t, fakeQueries{}, fakeAccessQueries{}, storage)
	target := "/internal/files/file/content?id=" + uuid.NewString() + "&serviceId=" + uuid.NewString()

	rec := testutil.Do(t, e, http.MethodGet, target, nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "data", rec.Body.String())
	requireStreamDeadline(t, storage)
}
