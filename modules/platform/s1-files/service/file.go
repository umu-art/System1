package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-files/storage"
	"system1/platform/s1-files/store/sqlc"
)

const dialogNotFound = "dialog not found"

// Storage — хранилище содержимого файлов.
type Storage interface {
	Put(ctx context.Context, key string, body io.Reader, contentType string) (int64, error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

type File struct {
	q             sqlc.Querier
	storage       Storage
	limiter       *Limiter
	streamTimeout time.Duration
	source        Source
}

func NewFile(q sqlc.Querier, storage Storage, limiter *Limiter, streamTimeout time.Duration, source Source) *File {
	return &File{q: q, storage: storage, limiter: limiter, streamTimeout: streamTimeout, source: source}
}

// Get возвращает неудалённый файл сервиса.
func (s *File) Get(ctx context.Context, id, serviceID uuid.UUID) (filesapi.FileDto, error) {
	row, err := s.get(ctx, id, serviceID)
	if err != nil {
		return filesapi.FileDto{}, err
	}
	return fileDto(row), nil
}

// Content открывает содержимое файла на STREAM_TIMEOUT, setWriteDeadline ограничивает тем же сроком отправку клиенту, тело закрывает вызывающий.
func (s *File) Content(ctx context.Context, id, serviceID uuid.UUID, setWriteDeadline func(time.Time)) (filesapi.FileDto, io.ReadCloser, error) {
	row, err := s.get(ctx, id, serviceID)
	if err != nil {
		return filesapi.FileDto{}, nil, err
	}
	streamCtx, cancel := context.WithTimeout(ctx, s.streamTimeout)
	body, err := s.storage.Get(streamCtx, storage.Key(row.ServiceID, row.DialogID, row.ID))
	if err != nil {
		cancel()
		return filesapi.FileDto{}, nil, fmt.Errorf("get content: %w", err)
	}
	deadline, _ := streamCtx.Deadline()
	setWriteDeadline(deadline)
	return fileDto(row), cancelOnClose{ReadCloser: body, cancel: cancel}, nil
}

// Delete помечает файл удалённым, содержимое в S3 остаётся.
func (s *File) Delete(ctx context.Context, id, serviceID uuid.UUID) error {
	n, err := s.q.RemoveFile(ctx, sqlc.RemoveFileParams{ID: id, ServiceID: serviceID})
	if err != nil {
		return fmt.Errorf("remove file: %w", err)
	}
	if n == 0 {
		return apperr.NotFound("file not found")
	}
	return nil
}

func (s *File) get(ctx context.Context, id, serviceID uuid.UUID) (sqlc.FilesFile, error) {
	row, err := s.q.GetFile(ctx, sqlc.GetFileParams{ID: id, ServiceID: serviceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.FilesFile{}, apperr.NotFound("file not found")
	}
	if err != nil {
		return sqlc.FilesFile{}, fmt.Errorf("get file: %w", err)
	}
	return row, nil
}

func (s *File) dialogExists(ctx context.Context, dialogID, serviceID uuid.UUID) (bool, error) {
	exists, err := s.q.DialogExists(ctx, sqlc.DialogExistsParams{ID: dialogID, ServiceID: serviceID})
	if err != nil {
		return false, fmt.Errorf("check dialog: %w", err)
	}
	return exists, nil
}

// cancelOnClose отменяет контекст скачивания, когда тело закрыто.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	defer c.cancel()
	return c.ReadCloser.Close()
}

// ListDialog возвращает страницу файлов диалога, новые первыми.
func (s *File) ListDialog(ctx context.Context, serviceID, dialogID uuid.UUID, page, size int32) (filesapi.FilePageDto, error) {
	exists, err := s.dialogExists(ctx, dialogID, serviceID)
	if err != nil {
		return filesapi.FilePageDto{}, err
	}
	if !exists {
		return filesapi.FilePageDto{}, apperr.NotFound(dialogNotFound)
	}
	rows, err := s.q.ListDialogFiles(ctx, sqlc.ListDialogFilesParams{
		DialogID: &dialogID, ServiceID: serviceID, Skip: skip(page, size), Size: size,
	})
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("list dialog files: %w", err)
	}
	total, err := s.q.CountDialogFiles(ctx, sqlc.CountDialogFilesParams{DialogID: &dialogID, ServiceID: serviceID})
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("count dialog files: %w", err)
	}
	return filePage(rows, total, page, size), nil
}

// ListService возвращает страницу общих файлов сервиса, новые первыми.
func (s *File) ListService(ctx context.Context, serviceID uuid.UUID, page, size int32) (filesapi.FilePageDto, error) {
	rows, err := s.q.ListServiceFiles(ctx, sqlc.ListServiceFilesParams{ServiceID: serviceID, Skip: skip(page, size), Size: size})
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("list service files: %w", err)
	}
	total, err := s.q.CountServiceFiles(ctx, serviceID)
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("count service files: %w", err)
	}
	return filePage(rows, total, page, size), nil
}

// List возвращает страницу файлов диалогов или общих файлов сервисов, serviceID и kind сужают выборку.
func (s *File) List(ctx context.Context, scope filesapi.FileScope, serviceID *uuid.UUID, kind *filesapi.FileKind, page, size int32) (filesapi.FilePageDto, error) {
	var k *string
	if kind != nil {
		v := string(*kind)
		k = &v
	}
	dialogFiles := scope == filesapi.FILESCOPE_DIALOG
	rows, err := s.q.ListFiles(ctx, sqlc.ListFilesParams{
		DialogFiles: dialogFiles, ServiceID: serviceID, Kind: k, Skip: skip(page, size), Size: size,
	})
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("list files: %w", err)
	}
	total, err := s.q.CountFiles(ctx, sqlc.CountFilesParams{DialogFiles: dialogFiles, ServiceID: serviceID, Kind: k})
	if err != nil {
		return filesapi.FilePageDto{}, fmt.Errorf("count files: %w", err)
	}
	return filePage(rows, total, page, size), nil
}

func fileDto(row sqlc.FilesFile) filesapi.FileDto {
	dto := filesapi.FileDto{
		Id:        row.ID.String(),
		ServiceId: row.ServiceID.String(),
		Kind:      filesapi.FileKind(row.Kind),
		MimeType:  row.MimeType,
		Size:      row.Size,
		Created:   row.Created,
	}
	if row.DialogID != nil {
		dto.DialogId = row.DialogID.String()
	}
	if row.Name != nil {
		dto.Name = *row.Name
	}
	return dto
}

func skip(page, size int32) int64 {
	return int64(page) * int64(size)
}

func filePage(rows []sqlc.FilesFile, total int64, page, size int32) filesapi.FilePageDto {
	items := make([]filesapi.FileDto, len(rows))
	for i, row := range rows {
		items[i] = fileDto(row)
	}
	return filesapi.FilePageDto{Items: items, Page: page, Size: size, Total: int32(total)}
}
