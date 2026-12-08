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
	"github.com/labstack/echo/v4"

	dialogsapi "s1_dialogs_api/models"
	filesroutes "s1_files_api/handlers"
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

// fakeQueries подменяет базу: запоминает новые файлы, err возвращает каждый запрос.
type fakeQueries struct {
	sqlc.Querier
	err     error
	newFile *sqlc.InsertFileParams
}

func (f *fakeQueries) InsertFile(_ context.Context, arg sqlc.InsertFileParams) (sqlc.FilesFile, error) {
	if f.err != nil {
		return sqlc.FilesFile{}, f.err
	}
	f.newFile = &arg
	return sqlc.FilesFile{
		ID: arg.ID, Created: created, Name: arg.Name, ServiceID: arg.ServiceID, DialogID: arg.DialogID,
		Kind: arg.Kind, MimeType: arg.MimeType, Size: arg.Size,
	}, nil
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

type deps struct {
	q       *fakeQueries
	storage *fakeStorage
	dialogs *fakeDialogs
	limiter *service.Limiter
}

func newDeps() *deps {
	return &deps{
		q:       &fakeQueries{},
		storage: &fakeStorage{objects: map[string][]byte{}, types: map[string]string{}},
		dialogs: &fakeDialogs{dialogs: map[uuid.UUID]uuid.UUID{}},
		limiter: service.NewLimiter(1, 50*time.Millisecond, streamTimeout),
	}
}

// withDialog задаёт существующий диалог, возвращает id сервиса и диалога.
func (d *deps) withDialog() (serviceID, dialogID uuid.UUID) {
	serviceID, dialogID = uuid.New(), uuid.New()
	d.dialogs.dialogs[dialogID] = serviceID
	return serviceID, dialogID
}

// server собирает Echo со всеми маршрутами files поверх фейков.
func (d *deps) server() *echo.Echo {
	log := slog.New(slog.DiscardHandler)
	e := httpx.New(log)
	filesroutes.RouteFileAPI(e, handler.NewFile(service.NewFile(d.q, d.storage, d.limiter, d.dialogs, source.New(log))))
	return e
}

func (d *deps) object(key string) []byte {
	return bytes.Clone(d.storage.objects[key])
}

var errDB = errors.New("db down")
