package handler_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/storage"
)

func uploadQuery(serviceID, dialogID uuid.UUID) url.Values {
	return url.Values{
		"serviceId": {serviceID.String()}, "dialogId": {dialogID.String()},
		"kind": {"document"}, "mimeType": {"application/pdf"}, "name": {"doc.pdf"},
	}
}

func upload(t *testing.T, d *deps, q url.Values, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/files/file/upload?"+q.Encode(), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	rec := httptest.NewRecorder()
	d.server(t).ServeHTTP(rec, req)
	return rec
}

func TestUploadFile(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := d.withDialog()

	rec := upload(t, d, uploadQuery(serviceID, dialogID), []byte("%PDF-1.7"))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FileDto](t, rec)
	require.Equal(t, filesapi.FileDto{
		Id: got.Id, ServiceId: serviceID.String(), DialogId: dialogID.String(), Kind: filesapi.FILEKIND_DOCUMENT,
		MimeType: "application/pdf", Size: 8, Name: "doc.pdf", Created: created,
	}, got)
	key := storage.Key(serviceID, &dialogID, uuid.MustParse(got.Id))
	require.Equal(t, []byte("%PDF-1.7"), d.object(key))
	require.Equal(t, "application/pdf", d.storage.types[key])
}

func TestUploadFileErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		setup  func(t *testing.T, d *deps, q url.Values)
	}{
		{"dialog not found", http.StatusNotFound, func(_ *testing.T, _ *deps, q url.Values) { q.Set("dialogId", uuid.NewString()) }},
		{"no mime type", http.StatusBadRequest, func(_ *testing.T, _ *deps, q url.Values) { q.Del("mimeType") }},
		{"bad mime type", http.StatusBadRequest, func(_ *testing.T, _ *deps, q url.Values) { q.Set("mimeType", "pdf") }},
		{"no kind", http.StatusBadRequest, func(_ *testing.T, _ *deps, q url.Values) { q.Del("kind") }},
		{"bad service id", http.StatusBadRequest, func(_ *testing.T, _ *deps, q url.Values) { q.Set("serviceId", "x") }},
		{"queue full", http.StatusInternalServerError, func(t *testing.T, d *deps, _ url.Values) {
			release, err := d.limiter.Acquire(t.Context())
			require.NoError(t, err)
			t.Cleanup(release)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDeps()
			serviceID, dialogID := d.withDialog()
			q := uploadQuery(serviceID, dialogID)
			tt.setup(t, d, q)

			rec := upload(t, d, q, []byte("%PDF-1.7"))

			require.Equal(t, tt.status, rec.Code, rec.Body.String())
			require.Nil(t, d.q.newFile)
		})
	}
}

func TestInternalUploadFileToMissingDialog(t *testing.T) {
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/files/file/upload?"+uploadQuery(uuid.New(), uuid.New()).Encode(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Nil(t, d.q.newFile)
}

func TestUploadFileStalledClientReleasesSlot(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := d.withDialog()
	srv := httptest.NewServer(d.server(t))
	t.Cleanup(srv.Close)
	body, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	go func() { _, _ = w.Write([]byte("partial")) }()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
		srv.URL+"/api/files/file/upload?"+uploadQuery(serviceID, dialogID).Encode(), body)
	require.NoError(t, err)
	start := time.Now()
	resp, err := srv.Client().Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}

	require.Less(t, time.Since(start), 5*streamTimeout)
	require.Nil(t, d.q.newFile)
	release, err := d.limiter.Acquire(t.Context())
	require.NoError(t, err)
	release()
}
