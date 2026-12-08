package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	filesroutes "s1_files_api/handlers"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
	"system1/platform/s1-files/handler"
	"system1/platform/s1-files/service"
	"system1/platform/s1-files/source"
	"system1/platform/s1-files/store/sqlc"
)

var created = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

// streamTimeout — STREAM_TIMEOUT в тестах.
const streamTimeout = 300 * time.Millisecond

// fakeQueries подменяет базу: хранит файлы в памяти, err возвращает каждый запрос.
type fakeQueries struct {
	sqlc.Querier
	err     error
	newFile *sqlc.InsertFileParams
	files   map[uuid.UUID]sqlc.FilesFile

	// page и total отдают все запросы списков, параметры последнего запроса запоминаются.
	page         []sqlc.FilesFile
	total        int64
	listDialog   *sqlc.ListDialogFilesParams
	countDialog  *sqlc.CountDialogFilesParams
	listService  *sqlc.ListServiceFilesParams
	countService *uuid.UUID
	listFiles    *sqlc.ListFilesParams
	countFiles   *sqlc.CountFilesParams
}

func (f *fakeQueries) ListDialogFiles(_ context.Context, arg sqlc.ListDialogFilesParams) ([]sqlc.FilesFile, error) {
	f.listDialog = &arg
	return f.page, f.err
}

func (f *fakeQueries) CountDialogFiles(_ context.Context, arg sqlc.CountDialogFilesParams) (int64, error) {
	f.countDialog = &arg
	return f.total, f.err
}

func (f *fakeQueries) ListServiceFiles(_ context.Context, arg sqlc.ListServiceFilesParams) ([]sqlc.FilesFile, error) {
	f.listService = &arg
	return f.page, f.err
}

func (f *fakeQueries) CountServiceFiles(_ context.Context, serviceID uuid.UUID) (int64, error) {
	f.countService = &serviceID
	return f.total, f.err
}

func (f *fakeQueries) ListFiles(_ context.Context, arg sqlc.ListFilesParams) ([]sqlc.FilesFile, error) {
	f.listFiles = &arg
	return f.page, f.err
}

func (f *fakeQueries) CountFiles(_ context.Context, arg sqlc.CountFilesParams) (int64, error) {
	f.countFiles = &arg
	return f.total, f.err
}

func (f *fakeQueries) InsertFile(_ context.Context, arg sqlc.InsertFileParams) (sqlc.FilesFile, error) {
	if f.err != nil {
		return sqlc.FilesFile{}, f.err
	}
	f.newFile = &arg
	row := sqlc.FilesFile{
		ID: arg.ID, Created: created, Name: arg.Name, ServiceID: arg.ServiceID, DialogID: arg.DialogID,
		Kind: arg.Kind, MimeType: arg.MimeType, Size: arg.Size,
	}
	f.files[row.ID] = row
	return row, nil
}

func (f *fakeQueries) GetFile(_ context.Context, arg sqlc.GetFileParams) (sqlc.FilesFile, error) {
	if f.err != nil {
		return sqlc.FilesFile{}, f.err
	}
	row, ok := f.files[arg.ID]
	if !ok || row.ServiceID != arg.ServiceID || row.Removed {
		return sqlc.FilesFile{}, pgx.ErrNoRows
	}
	return row, nil
}

func (f *fakeQueries) RemoveFile(_ context.Context, arg sqlc.RemoveFileParams) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	row, ok := f.files[arg.ID]
	if !ok || row.ServiceID != arg.ServiceID || row.Removed {
		return 0, nil
	}
	row.Removed = true
	f.files[arg.ID] = row
	return 1, nil
}

// fakeStorage хранит объекты в памяти.
type fakeStorage struct {
	objects map[string][]byte
	types   map[string]string
	deleted []string
}

func (f *fakeStorage) Put(_ context.Context, key string, body io.Reader, contentType string) (int64, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return 0, fmt.Errorf("put object: %w", err)
	}
	f.objects[key], f.types[key] = b, contentType
	return int64(len(b)), nil
}

func (f *fakeStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := f.objects[key]
	if !ok {
		return nil, errors.New("get object: no such key")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (f *fakeStorage) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	delete(f.objects, key)
	return nil
}

// fakeDialogs знает диалоги из dialogs, err возвращает каждый вызов.
type fakeDialogs struct {
	dialogs map[uuid.UUID]uuid.UUID
	err     error
}

func (f *fakeDialogs) GetDialog(_ context.Context, id, serviceID uuid.UUID) (dialogsapi.DialogDto, error) {
	if f.err != nil {
		return dialogsapi.DialogDto{}, f.err
	}
	if s, ok := f.dialogs[id]; !ok || s != serviceID {
		return dialogsapi.DialogDto{}, apperr.NotFound("dialog not found")
	}
	return dialogsapi.DialogDto{Id: id.String(), ServiceId: serviceID.String()}, nil
}

// fakeOwners знает сервисы из services.
type fakeOwners struct {
	services map[uuid.UUID]bool
}

func (f *fakeOwners) GetService(_ context.Context, id uuid.UUID) (ownersapi.ServiceDto, error) {
	if !f.services[id] {
		return ownersapi.ServiceDto{}, apperr.NotFound("service not found")
	}
	return ownersapi.ServiceDto{Id: id.String()}, nil
}

type deps struct {
	q       *fakeQueries
	storage *fakeStorage
	dialogs *fakeDialogs
	owners  *fakeOwners
	limiter *service.Limiter
}

func newDeps() *deps {
	return &deps{
		q:       &fakeQueries{files: map[uuid.UUID]sqlc.FilesFile{}},
		storage: &fakeStorage{objects: map[string][]byte{}, types: map[string]string{}},
		dialogs: &fakeDialogs{dialogs: map[uuid.UUID]uuid.UUID{}},
		owners:  &fakeOwners{services: map[uuid.UUID]bool{}},
		limiter: service.NewLimiter(1, 50*time.Millisecond),
	}
}

// withDialog задаёт существующий диалог, возвращает id сервиса и диалога.
func (d *deps) withDialog() (serviceID, dialogID uuid.UUID) {
	serviceID, dialogID = uuid.New(), uuid.New()
	d.dialogs.dialogs[dialogID] = serviceID
	return serviceID, dialogID
}

// withService задаёт существующий сервис и возвращает его id.
func (d *deps) withService() uuid.UUID {
	id := uuid.New()
	d.owners.services[id] = true
	return id
}

// server собирает Echo со всеми маршрутами files поверх фейков.
func (d *deps) server() *echo.Echo {
	log := slog.New(slog.DiscardHandler)
	e := httpx.New(log)
	files := service.NewFile(d.q, d.storage, d.limiter, streamTimeout, d.dialogs, d.owners, source.New(log))
	filesroutes.RouteFileAPI(e, handler.NewFile(files))
	filesroutes.RouteServiceFileAPI(e, handler.NewServiceFile(files))
	filesroutes.RouteDialogFileAPI(e, handler.NewDialogFile(files))
	return e
}

func (d *deps) object(key string) []byte {
	return bytes.Clone(d.storage.objects[key])
}

var errDB = errors.New("db down")
