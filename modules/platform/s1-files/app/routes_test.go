package app

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
)

const unreachableSourceURL = "http://127.0.0.1:1/photo"

var (
	foreignServiceID = uuid.New()

	byService        = "?serviceId=" + foreignServiceID.String()
	byFile           = byService + "&id=" + uuid.NewString()
	byDialog         = byService + "&dialogId=" + uuid.NewString()
	uploadedFileMeta = "&kind=photo&mimeType=image/png"
)

type routeRequest struct {
	method, path string
	query        string
	body         any
}

func (r routeRequest) target() string {
	return r.path + r.query
}

var foreignDataRoutes = []struct {
	routeRequest
	want int
}{
	{routeRequest{method: http.MethodPost, path: "/api/files/file/upload", query: byDialog + uploadedFileMeta}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/files/file", query: byFile}, http.StatusNotFound},
	{routeRequest{method: http.MethodDelete, path: "/api/files/file", query: byFile}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/files/file/content", query: byFile}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/files/file/list", query: byService + "&scope=dialog"}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/files/file/list", query: "?scope=dialog"}, http.StatusForbidden},
	{routeRequest{method: http.MethodGet, path: "/api/files/dialog-file/list", query: byDialog}, http.StatusNotFound},
	{routeRequest{method: http.MethodPost, path: "/api/files/service-file/import", body: filesapi.ImportServiceFileRequest{
		ServiceId: foreignServiceID.String(), Kind: filesapi.FILEKIND_PHOTO, Source: filesapi.FileSource{Url: unreachableSourceURL},
	}}, http.StatusUnprocessableEntity},
	{routeRequest{method: http.MethodPost, path: "/api/files/service-file/upload", query: byService + uploadedFileMeta}, http.StatusNotFound},
	{routeRequest{method: http.MethodGet, path: "/api/files/service-file/list", query: byService}, http.StatusNotFound},
}

var internalRoutes = []struct {
	method, path string
}{
	{http.MethodPost, "/internal/files/file/import"},
	{http.MethodPost, "/internal/files/file/upload"},
	{http.MethodGet, "/internal/files/file/content"},
}

var publicRoutes = []struct {
	method, path string
}{
	{http.MethodGet, "/healthz"},
	{http.MethodGet, "/readyz"},
}

func TestEveryRouteIsInTables(t *testing.T) {
	e, _ := newTestServer(t, panickingQueries{}, fakeAccessQueries{}, &fakeStorage{})

	listed := map[string]bool{}
	for _, r := range foreignDataRoutes {
		listed[r.method+" "+r.path] = true
	}
	for _, r := range internalRoutes {
		listed[r.method+" "+r.path] = true
	}
	for _, r := range publicRoutes {
		listed[r.method+" "+r.path] = true
	}
	var registered []string
	for _, r := range e.Routes() {
		registered = append(registered, r.Method+" "+r.Path)
	}

	require.ElementsMatch(t, registered, slices.Collect(maps.Keys(listed)))
}

func TestLoginRequiredRoutes(t *testing.T) {
	e, key := newTestServer(t, panickingQueries{}, fakeAccessQueries{roleErr: pgx.ErrNoRows}, &fakeStorage{})
	removedUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, r := range foreignDataRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.target(), r.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "token required")

			rec = testutil.Do(t, removedUser, r.method, r.target(), r.body)
			require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "owner not found")
		})
	}
}

func TestClassicUserIsRejectedFromForeignData(t *testing.T) {
	for _, r := range foreignDataRoutes {
		t.Run(r.method+" "+r.target(), func(t *testing.T) {
			storage := &fakeStorage{}
			e, key := newTestServer(t, panickingQueries{}, fakeAccessQueries{role: "classic"}, storage)
			classicUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

			rec := testutil.Do(t, classicUser, r.method, r.target(), r.body)

			require.Equal(t, r.want, rec.Code, rec.Body.String())
			require.Zero(t, storage.calls)
		})
	}
}

type readCounter struct {
	reads int
}

func (r *readCounter) Read([]byte) (int, error) {
	r.reads++
	return 0, io.EOF
}

func TestForeignUploadIsRejectedBeforeReadingBody(t *testing.T) {
	e, key := newTestServer(t, fakeQueries{}, fakeAccessQueries{role: "classic"}, &fakeStorage{})
	classicUser := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	for _, target := range []string{
		"/api/files/file/upload" + byDialog + uploadedFileMeta,
		"/api/files/service-file/upload" + byService + uploadedFileMeta,
	} {
		t.Run(target, func(t *testing.T) {
			body := &readCounter{}
			rec := httptest.NewRecorder()

			classicUser.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, target, body))

			require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
			require.Zero(t, body.reads)
		})
	}
}

func TestAdminListsFilesOfAllServices(t *testing.T) {
	e, key := newTestServer(t, fakeQueries{}, fakeAccessQueries{role: "admin"}, &fakeStorage{})
	admin := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	rec := testutil.Do(t, admin, http.MethodGet, "/api/files/file/list?scope=dialog", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, testutil.DecodeJSON[filesapi.FilePageDto](t, rec).Items, 1)
}

func TestWebImportFileIsRemoved(t *testing.T) {
	e, key := newTestServer(t, fakeQueries{}, fakeAccessQueries{role: "admin"}, &fakeStorage{})
	admin := testutil.WithToken(e, testutil.SignToken(t, key, uuid.New()))

	rec := testutil.Do(t, admin, http.MethodPost, "/api/files/file/import", map[string]any{})

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestInternalRoutesWithoutToken(t *testing.T) {
	e, _ := newTestServer(t, panickingQueries{}, fakeAccessQueries{}, &fakeStorage{})

	for _, r := range internalRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, map[string]any{})

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestPublicRoutes(t *testing.T) {
	e, _ := newTestServer(t, panickingQueries{}, fakeAccessQueries{}, &fakeStorage{})

	for _, r := range publicRoutes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			rec := testutil.Do(t, e, r.method, r.path, nil)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		})
	}
}
