package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/storage"
)

// pngHead — начало PNG-файла, по нему определяется image/png.
var pngHead = []byte("\x89PNG\r\n\x1a\n0000")

// serveSource поднимает источник, который отвечает status с телом body и Content-Type contentType.
func serveSource(t *testing.T, status int, contentType string, body []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer x", r.Header.Get("Authorization"))
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/photo"
}

func importBody(serviceID, dialogID uuid.UUID, url string) map[string]any {
	return map[string]any{
		"serviceId": serviceID, "dialogId": dialogID, "kind": "photo", "name": "photo.png",
		"source": map[string]any{"url": url, "headers": map[string]string{"Authorization": "Bearer x"}},
	}
}

func TestImportFile(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := d.withDialog()
	url := serveSource(t, http.StatusOK, "image/jpeg", []byte("jpeg"))

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/files/file/import", importBody(serviceID, dialogID, url))

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FileDto](t, rec)
	id := uuid.MustParse(got.Id)
	require.Equal(t, filesapi.FileDto{
		Id: got.Id, ServiceId: serviceID.String(), DialogId: dialogID.String(), Kind: filesapi.FILEKIND_PHOTO,
		MimeType: "image/jpeg", Size: 4, Name: "photo.png", Created: created,
	}, got)
	key := storage.Key(serviceID, &dialogID, id)
	require.Equal(t, []byte("jpeg"), d.object(key))
	require.Equal(t, "image/jpeg", d.storage.types[key])
}

func TestImportFileMimeType(t *testing.T) {
	tests := []struct {
		name, declared, sourceType string
		want                       string
	}{
		{"declared wins", "image/webp", "image/jpeg", "image/webp"},
		{"source type", "", "image/jpeg", "image/jpeg"},
		{"sniff generic type", "", "application/octet-stream", "image/png"},
		{"sniff missing type", "", "", "image/png"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDeps()
			serviceID, dialogID := d.withDialog()
			body := importBody(serviceID, dialogID, serveSource(t, http.StatusOK, tt.sourceType, pngHead))
			if tt.declared != "" {
				body["mimeType"] = tt.declared
			}

			rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/files/file/import", body)

			require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
			require.Equal(t, tt.want, testutil.DecodeJSON[filesapi.FileDto](t, rec).MimeType)
			require.Equal(t, int64(len(pngHead)), d.q.newFile.Size)
		})
	}
}

func TestImportFileErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		setup  func(t *testing.T, d *deps, body map[string]any)
	}{
		{"dialog not found", http.StatusUnprocessableEntity, func(_ *testing.T, _ *deps, body map[string]any) {
			body["dialogId"] = uuid.New()
		}},
		{"source 4xx", http.StatusUnprocessableEntity, func(t *testing.T, _ *deps, body map[string]any) {
			body["source"].(map[string]any)["url"] = serveSource(t, http.StatusForbidden, "", nil)
		}},
		{"source 5xx", http.StatusBadGateway, func(t *testing.T, _ *deps, body map[string]any) {
			body["source"].(map[string]any)["url"] = serveSource(t, http.StatusBadGateway, "", nil)
		}},
		{"source unavailable", http.StatusBadGateway, func(_ *testing.T, _ *deps, body map[string]any) {
			body["source"].(map[string]any)["url"] = "http://127.0.0.1:1/photo"
		}},
		{"source breaks mid-stream", http.StatusBadGateway, func(t *testing.T, _ *deps, body map[string]any) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "image/jpeg")
				w.Header().Set("Content-Length", strconv.Itoa(100))
				_, _ = w.Write([]byte("short"))
			}))
			t.Cleanup(srv.Close)
			body["source"].(map[string]any)["url"] = srv.URL
		}},
		{"queue full", http.StatusInternalServerError, func(t *testing.T, d *deps, _ map[string]any) {
			release, err := d.limiter.Acquire(t.Context())
			require.NoError(t, err)
			t.Cleanup(release)
		}},
		{"bad kind", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) { body["kind"] = "sticker" }},
		{"no kind", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) { delete(body, "kind") }},
		{"bad url", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) {
			body["source"].(map[string]any)["url"] = "ftp://example.org/x"
		}},
		{"transport header", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) {
			body["source"].(map[string]any)["headers"] = map[string]string{"Connection": "X-S1-External-Fetch"}
		}},
		{"bad mime type", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) { body["mimeType"] = "not a type" }},
		{"bad dialog id", http.StatusBadRequest, func(_ *testing.T, _ *deps, body map[string]any) { body["dialogId"] = "x" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDeps()
			serviceID, dialogID := d.withDialog()
			body := importBody(serviceID, dialogID, serveSource(t, http.StatusOK, "image/jpeg", []byte("jpeg")))
			tt.setup(t, d, body)

			rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/files/file/import", body)

			require.Equal(t, tt.status, rec.Code, rec.Body.String())
			require.Nil(t, d.q.newFile)
		})
	}
}

func TestImportFileInsertFailRemovesObject(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := d.withDialog()
	d.q.err = errDB

	rec := testutil.Do(t, d.server(t), http.MethodPost, "/internal/files/file/import",
		importBody(serviceID, dialogID, serveSource(t, http.StatusOK, "image/jpeg", []byte("jpeg"))))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Len(t, d.storage.deleted, 1)
	require.Empty(t, d.storage.objects)
}
