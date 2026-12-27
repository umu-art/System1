package handler_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	filesapi "s1_files_api/models"
	"system1/platform/internal/testutil"
	"system1/platform/s1-files/store/sqlc"
)

// withPage задаёт строки и общее число, которые вернут запросы списков.
func withPage(d *deps, serviceID uuid.UUID, dialogID *uuid.UUID) sqlc.FilesFile {
	row := sqlc.FilesFile{ID: uuid.New(), Created: created, ServiceID: serviceID, DialogID: dialogID, Kind: "photo", MimeType: "image/png", Size: 3}
	d.q.page, d.q.total = []sqlc.FilesFile{row}, 41
	return row
}

func TestListDialogFiles(t *testing.T) {
	d := newDeps()
	serviceID, dialogID := d.withDialog()
	row := withPage(d, serviceID, &dialogID)

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/files/dialog-file/list?serviceId="+serviceID.String()+"&dialogId="+dialogID.String()+"&page=2&size=10", nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FilePageDto](t, rec)
	require.Equal(t, int32(2), got.Page)
	require.Equal(t, int32(10), got.Size)
	require.Equal(t, int32(41), got.Total)
	require.Len(t, got.Items, 1)
	require.Equal(t, row.ID.String(), got.Items[0].Id)
	require.Equal(t, dialogID.String(), got.Items[0].DialogId)
	require.Equal(t, &sqlc.ListDialogFilesParams{DialogID: &dialogID, ServiceID: serviceID, Skip: 20, Size: 10}, d.q.listDialog)
	require.Equal(t, &sqlc.CountDialogFilesParams{DialogID: &dialogID, ServiceID: serviceID}, d.q.countDialog)
}

func TestListFilesOfMissingDialog(t *testing.T) {
	d := newDeps()

	rec := testutil.Do(t, d.server(t), http.MethodGet,
		"/api/files/dialog-file/list?serviceId="+uuid.NewString()+"&dialogId="+uuid.NewString(), nil)

	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Nil(t, d.q.listDialog)
}

func TestListServiceFiles(t *testing.T) {
	d := newDeps()
	serviceID := uuid.New()
	withPage(d, serviceID, nil)

	rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/files/service-file/list?serviceId="+serviceID.String(), nil)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := testutil.DecodeJSON[filesapi.FilePageDto](t, rec)
	require.Equal(t, int32(20), got.Size)
	require.Empty(t, got.Items[0].DialogId)
	require.Equal(t, &sqlc.ListServiceFilesParams{ServiceID: serviceID, Skip: 0, Size: 20}, d.q.listService)
	require.Equal(t, &serviceID, d.q.countService)
}

func TestListFiles(t *testing.T) {
	serviceID := uuid.New()
	kind := "video"
	tests := []struct {
		name  string
		query string
		want  sqlc.CountFilesParams
	}{
		{"dialog files", "scope=dialog", sqlc.CountFilesParams{DialogFiles: true}},
		{"service files of one service", "scope=service&serviceId=" + serviceID.String(), sqlc.CountFilesParams{ServiceID: &serviceID}},
		{"by kind", "scope=dialog&kind=video", sqlc.CountFilesParams{DialogFiles: true, Kind: &kind}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDeps()
			withPage(d, serviceID, nil)

			rec := testutil.Do(t, d.server(t), http.MethodGet, "/api/files/file/list?"+tt.query+"&size=5", nil)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, int32(41), testutil.DecodeJSON[filesapi.FilePageDto](t, rec).Total)
			require.Equal(t, &tt.want, d.q.countFiles)
			require.Equal(t, &sqlc.ListFilesParams{
				DialogFiles: tt.want.DialogFiles, ServiceID: tt.want.ServiceID, Kind: tt.want.Kind, Skip: 0, Size: 5,
			}, d.q.listFiles)
		})
	}
}

func TestListErrors(t *testing.T) {
	sid := uuid.NewString()
	for _, target := range []string{
		"/api/files/file/list",
		"/api/files/file/list?scope=all",
		"/api/files/file/list?scope=dialog&kind=sticker",
		"/api/files/file/list?scope=dialog&serviceId=x",
		"/api/files/file/list?scope=dialog&size=101",
		"/api/files/file/list?scope=dialog&page=-1",
		"/api/files/service-file/list",
		"/api/files/service-file/list?serviceId=" + sid + "&size=0",
		"/api/files/dialog-file/list?serviceId=" + sid,
	} {
		d := newDeps()
		rec := testutil.Do(t, d.server(t), http.MethodGet, target, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, target)
	}
}
