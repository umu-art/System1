package files

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/testutil"
)

func server(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return New(srv.URL+"/", testutil.DiscardLog())
}

func TestImportFile(t *testing.T) {
	req := filesapi.ImportFileRequest{
		ServiceId: uuid.NewString(),
		DialogId:  uuid.NewString(),
		Source:    filesapi.FileSource{Url: "https://example.com/f.jpg"},
		Kind:      filesapi.FILEKIND_PHOTO,
	}
	id := uuid.NewString()
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/files/file/import", r.URL.Path)
		var got filesapi.ImportFileRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		require.Equal(t, req, got)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: id})
	})

	dto, err := c.ImportFile(t.Context(), req)

	require.NoError(t, err)
	require.Equal(t, id, dto.Id)
}

func TestImportFileErrors(t *testing.T) {
	for status, kind := range map[int]apperr.Kind{
		http.StatusBadRequest:          apperr.KindInvalid,
		http.StatusUnprocessableEntity: apperr.KindUnprocessable,
		http.StatusNotImplemented:      apperr.KindNotImplemented,
		http.StatusRequestTimeout:      0,
		http.StatusTooManyRequests:     0,
		http.StatusBadGateway:          0,
		http.StatusServiceUnavailable:  0,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			c := server(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })

			_, err := c.ImportFile(t.Context(), filesapi.ImportFileRequest{})

			require.Error(t, err)
			ae, ok := apperr.As(err)
			if kind == 0 {
				require.False(t, ok)
				return
			}
			require.True(t, ok)
			require.Equal(t, kind, ae.Kind)
		})
	}
}

func TestGetFile(t *testing.T) {
	id, serviceID := uuid.New(), uuid.New()
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/files/file", r.URL.Path)
		require.Equal(t, id.String(), r.URL.Query().Get("id"))
		require.Equal(t, serviceID.String(), r.URL.Query().Get("serviceId"))
		_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: id.String(), Kind: filesapi.FILEKIND_DOCUMENT, Size: 10})
	})

	dto, err := c.GetFile(t.Context(), id, serviceID)

	require.NoError(t, err)
	require.Equal(t, filesapi.FileDto{Id: id.String(), Kind: filesapi.FILEKIND_DOCUMENT, Size: 10}, dto)
}

func TestGetFileNotFound(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })

	_, err := c.GetFile(t.Context(), uuid.New(), uuid.New())

	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindNotFound, ae.Kind)
}

func TestGetFileContent(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/files/file/content", r.URL.Path)
		_, _ = io.WriteString(w, "содержимое")
	})

	body, err := c.GetFileContent(t.Context(), uuid.New(), uuid.New())
	require.NoError(t, err)
	defer func() { _ = body.Close() }()
	got, err := io.ReadAll(body)

	require.NoError(t, err)
	require.Equal(t, "содержимое", string(got))
}

func TestGetFileContentNotFound(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })

	_, err := c.GetFileContent(t.Context(), uuid.New(), uuid.New())

	ae, ok := apperr.As(err)
	require.True(t, ok)
	require.Equal(t, apperr.KindNotFound, ae.Kind)
}
