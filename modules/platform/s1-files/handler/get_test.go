package handler_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
)

// withFile загружает файл диалога и возвращает его.
func withFile(t *testing.T, d *deps, content []byte) filesapi.FileDto {
	t.Helper()
	serviceID, dialogID := d.withDialog()
	rec := upload(t, d, uploadQuery(serviceID, dialogID), content)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	return testutil.DecodeJSON[filesapi.FileDto](t, rec)
}

func fileTarget(path string, f filesapi.FileDto) string {
	return path + "?" + url.Values{"id": {f.Id}, "serviceId": {f.ServiceId}}.Encode()
}

func TestGetFile(t *testing.T) {
	d := newDeps()
	f := withFile(t, d, []byte("%PDF-1.7"))

	rec := testutil.Do(t, d.server(t), http.MethodGet, fileTarget("/api/files/file", f), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, f, testutil.DecodeJSON[filesapi.FileDto](t, rec))
}

func TestGetFileContent(t *testing.T) {
	d := newDeps()
	f := withFile(t, d, []byte("%PDF-1.7"))
	srv := httptest.NewServer(d.server(t))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+fileTarget("/api/files/file/content", f), nil)
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/pdf", resp.Header.Get("Content-Type"))
	require.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	require.Equal(t, "sandbox", resp.Header.Get("Content-Security-Policy"))
	require.Equal(t, "attachment; filename=doc.pdf", resp.Header.Get("Content-Disposition"))
	require.Equal(t, int64(8), resp.ContentLength)
	require.Equal(t, []byte("%PDF-1.7"), body)
}

func TestDeleteFile(t *testing.T) {
	d := newDeps()
	f := withFile(t, d, []byte("%PDF-1.7"))

	rec := testutil.Do(t, d.server(t), http.MethodDelete, fileTarget("/api/files/file", f), nil)

	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	for _, path := range []string{"/api/files/file", "/api/files/file/content"} {
		require.Equal(t, http.StatusNotFound, testutil.Do(t, d.server(t), http.MethodGet, fileTarget(path, f), nil).Code, path)
	}
	require.Equal(t, http.StatusNotFound, testutil.Do(t, d.server(t), http.MethodDelete, fileTarget("/api/files/file", f), nil).Code)
	require.Len(t, d.storage.objects, 1)
}

func TestFileNotFound(t *testing.T) {
	d := newDeps()
	f := withFile(t, d, []byte("x"))
	other := f
	other.ServiceId = uuid.NewString()
	missing := f
	missing.Id = uuid.NewString()

	for _, path := range []string{"/api/files/file", "/api/files/file/content"} {
		for _, target := range []filesapi.FileDto{other, missing} {
			require.Equal(t, http.StatusNotFound, testutil.Do(t, d.server(t), http.MethodGet, fileTarget(path, target), nil).Code, path)
		}
	}
	require.Equal(t, http.StatusNotFound, testutil.Do(t, d.server(t), http.MethodDelete, fileTarget("/api/files/file", other), nil).Code)
	require.Equal(t, http.StatusBadRequest, testutil.Do(t, d.server(t), http.MethodGet, "/api/files/file?id=x&serviceId="+f.ServiceId, nil).Code)
}
