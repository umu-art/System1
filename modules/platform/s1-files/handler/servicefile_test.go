package handler_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/storage"
)

func importServiceBody(serviceID uuid.UUID, url string) map[string]any {
	return map[string]any{
		"serviceId": serviceID, "kind": "photo",
		"source": map[string]any{"url": url, "headers": map[string]string{"Authorization": "Bearer x"}},
	}
}

func uploadService(t *testing.T, d *deps, q url.Values, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/files/service-file/upload?"+q.Encode(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	rec := httptest.NewRecorder()
	d.server(t).ServeHTTP(rec, req)
	return rec
}

func TestImportServiceFile(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/files/service-file/import",
		importServiceBody(serviceID, serveSource(t, http.StatusOK, "", pngHead)))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FileDto](t, rec)
	require.Equal(t, filesapi.FileDto{
		Id: got.Id, ServiceId: serviceID.String(), Kind: filesapi.FILEKIND_PHOTO,
		MimeType: "image/png", Size: int64(len(pngHead)), Created: created,
	}, got)
	require.Equal(t, pngHead, d.object(storage.Key(serviceID, nil, uuid.MustParse(got.Id))))
}

func TestUploadServiceFile(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()
	q := url.Values{"serviceId": {serviceID.String()}, "kind": {"photo"}, "mimeType": {"image/png"}, "name": {"logo.png"}}

	rec := uploadService(t, d, q, pngHead)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FileDto](t, rec)
	require.Empty(t, got.DialogId)
	require.Equal(t, "logo.png", got.Name)
	require.Equal(t, pngHead, d.object(storage.Key(serviceID, nil, uuid.MustParse(got.Id))))

	rec = testutil.Do(t, d.server(t), http.MethodGet, fileTarget("/api/files/file", got), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestServiceFileErrors(t *testing.T) {
	d := newDeps()
	d.q.serviceVisible = false
	missing := uuid.New()
	url := serveSource(t, http.StatusOK, "image/png", pngHead)

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/api/files/service-file/import", importServiceBody(missing, url))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	q := map[string][]string{"serviceId": {missing.String()}, "kind": {"photo"}, "mimeType": {"image/png"}}
	require.Equal(t, http.StatusNotFound, uploadService(t, d, q, pngHead).Code)

	d.q.serviceVisible = true
	body := importServiceBody(uuid.New(), url)
	body["kind"] = "sticker"
	require.Equal(t, http.StatusBadRequest, testutil.Do(t, d.server(t), http.MethodPost, "/api/files/service-file/import", body).Code)
	require.Nil(t, d.q.newFile)
}
