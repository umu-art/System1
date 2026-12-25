package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-files/storage"
	"system1/platform/s1-files/store/sqlc"
)

// cleanupTimeout — сколько ждём удаления объекта, если запись о файле сохранить не удалось.
const cleanupTimeout = 10 * time.Second

// Source скачивает файл по ссылке.
type Source interface {
	Open(ctx context.Context, url string, headers map[string]string) (io.ReadCloser, string, error)
}

// fileMeta — данные нового файла из запроса.
type fileMeta struct {
	serviceID uuid.UUID
	dialogID  *uuid.UUID
	kind      filesapi.FileKind
	mimeType  string
	name      string
}

// Import скачивает файл диалога по ссылке и сохраняет его.
func (s *File) Import(ctx context.Context, serviceID, dialogID uuid.UUID, req filesapi.ImportFileRequest) (filesapi.FileDto, error) {
	if err := s.checkDialog(ctx, dialogID, serviceID); err != nil {
		return filesapi.FileDto{}, err
	}
	m := fileMeta{serviceID: serviceID, dialogID: &dialogID, kind: req.Kind, mimeType: req.MimeType, name: req.Name}
	return s.importFrom(ctx, m, req.Source)
}

// Upload — файл из тела запроса.
type Upload struct {
	Kind     filesapi.FileKind
	MimeType string
	Name     string
	Body     io.Reader
	// SetReadDeadline ограничивает чтение Body, иначе зависший клиент держит место загрузки дольше STREAM_TIMEOUT.
	SetReadDeadline func(time.Time)
}

// Upload сохраняет файл диалога из тела запроса.
func (s *File) Upload(ctx context.Context, serviceID, dialogID uuid.UUID, up Upload) (filesapi.FileDto, error) {
	if err := s.checkDialog(ctx, dialogID, serviceID); err != nil {
		return filesapi.FileDto{}, err
	}
	m := fileMeta{serviceID: serviceID, dialogID: &dialogID, kind: up.Kind, mimeType: up.MimeType, name: up.Name}
	return s.upload(ctx, m, up)
}

func (s *File) checkDialog(ctx context.Context, dialogID, serviceID uuid.UUID) error {
	exists, err := s.q.DialogExists(ctx, sqlc.DialogExistsParams{ID: dialogID, ServiceID: serviceID})
	if err != nil {
		return fmt.Errorf("check dialog: %w", err)
	}
	if !exists {
		return apperr.Unprocessable("dialog not found")
	}
	return nil
}

// ImportService скачивает общий файл сервиса по ссылке и сохраняет его.
func (s *File) ImportService(ctx context.Context, serviceID uuid.UUID, req filesapi.ImportServiceFileRequest) (filesapi.FileDto, error) {
	if err := s.checkService(ctx, serviceID); err != nil {
		return filesapi.FileDto{}, err
	}
	m := fileMeta{serviceID: serviceID, kind: req.Kind, mimeType: req.MimeType, name: req.Name}
	return s.importFrom(ctx, m, req.Source)
}

// UploadService сохраняет общий файл сервиса из тела запроса.
func (s *File) UploadService(ctx context.Context, serviceID uuid.UUID, up Upload) (filesapi.FileDto, error) {
	if err := s.checkService(ctx, serviceID); err != nil {
		return filesapi.FileDto{}, err
	}
	m := fileMeta{serviceID: serviceID, kind: up.Kind, mimeType: up.MimeType, name: up.Name}
	return s.upload(ctx, m, up)
}

func (s *File) checkService(ctx context.Context, serviceID uuid.UUID) error {
	exists, err := s.q.ServiceExists(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("check service: %w", err)
	}
	if !exists {
		return apperr.Unprocessable("service not found")
	}
	return nil
}

// importFrom скачивает файл из src в S3 и сохраняет запись о нём, ошибка чтения источника даёт 502.
func (s *File) importFrom(ctx context.Context, m fileMeta, src filesapi.FileSource) (filesapi.FileDto, error) {
	release, err := s.limiter.Acquire(ctx)
	if err != nil {
		return filesapi.FileDto{}, err
	}
	defer release()
	streamCtx, cancel := context.WithTimeout(ctx, s.streamTimeout)
	defer cancel()

	body, sourceType, err := s.source.Open(streamCtx, src.Url, src.Headers)
	if err != nil {
		return filesapi.FileDto{}, err
	}
	defer func() { _ = body.Close() }()
	tracked := &readTracker{r: body}
	var r io.Reader
	if m.mimeType, r, err = detectMime(m.mimeType, sourceType, tracked); err != nil {
		return filesapi.FileDto{}, apperr.BadGateway("read source", err)
	}
	dto, err := s.save(ctx, streamCtx, m, r)
	if err != nil && tracked.err != nil {
		return filesapi.FileDto{}, apperr.BadGateway("read source", errors.Join(err, tracked.err))
	}
	return dto, err
}

// upload пишет тело запроса в S3 и сохраняет запись о файле.
func (s *File) upload(ctx context.Context, m fileMeta, up Upload) (filesapi.FileDto, error) {
	release, err := s.limiter.Acquire(ctx)
	if err != nil {
		return filesapi.FileDto{}, err
	}
	defer release()
	streamCtx, cancel := context.WithTimeout(ctx, s.streamTimeout)
	defer cancel()
	deadline, _ := streamCtx.Deadline()
	up.SetReadDeadline(deadline)
	return s.save(ctx, streamCtx, m, up.Body)
}

// save потоково пишет body в S3 и сохраняет запись о файле, если запись не сохранилась, объект удаляется.
func (s *File) save(ctx, streamCtx context.Context, m fileMeta, body io.Reader) (filesapi.FileDto, error) {
	id := uuid.New()
	key := storage.Key(m.serviceID, m.dialogID, id)
	size, err := s.storage.Put(streamCtx, key, body, m.mimeType)
	if err != nil {
		return filesapi.FileDto{}, fmt.Errorf("put file: %w", err)
	}
	row, err := s.q.InsertFile(ctx, sqlc.InsertFileParams{
		ID:        id,
		Name:      optional(m.name),
		ServiceID: m.serviceID,
		DialogID:  m.dialogID,
		Kind:      string(m.kind),
		MimeType:  m.mimeType,
		Size:      size,
	})
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()
		return filesapi.FileDto{}, errors.Join(fmt.Errorf("insert file: %w", err), s.storage.Delete(cleanupCtx, key))
	}
	return fileDto(row), nil
}

// readTracker запоминает ошибку чтения, чтобы отличить сбой источника от сбоя S3.
type readTracker struct {
	r   io.Reader
	err error
}

func (t *readTracker) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		t.err = err
	}
	return n, err
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
