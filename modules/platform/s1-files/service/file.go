package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
	ownersapi "s1_owners_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-files/storage"
	"system1/platform/s1-files/store/sqlc"
)

// cleanupTimeout — сколько ждём удаления объекта, если запись о файле сохранить не удалось.
const cleanupTimeout = 10 * time.Second

// Dialogs — сервис диалогов, через него service узнаёт, что диалог есть в сервисе.
type Dialogs interface {
	GetDialog(ctx context.Context, id, serviceID uuid.UUID) (dialogsapi.DialogDto, error)
}

// Owners — сервис владельцев, через него service узнаёт, что сервис существует.
type Owners interface {
	GetService(ctx context.Context, id uuid.UUID) (ownersapi.ServiceDto, error)
}

// Storage — хранилище содержимого файлов.
type Storage interface {
	Put(ctx context.Context, key string, body io.Reader, contentType string) (int64, error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// Source скачивает файл по ссылке.
type Source interface {
	Open(ctx context.Context, url string, headers map[string]string) (io.ReadCloser, string, error)
}

type File struct {
	q             sqlc.Querier
	storage       Storage
	limiter       *Limiter
	streamTimeout time.Duration
	dialogs       Dialogs
	owners        Owners
	source        Source
}

func NewFile(q sqlc.Querier, storage Storage, limiter *Limiter, streamTimeout time.Duration, dialogs Dialogs, owners Owners, source Source) *File {
	return &File{q: q, storage: storage, limiter: limiter, streamTimeout: streamTimeout, dialogs: dialogs, owners: owners, source: source}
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
	_, err := s.dialogs.GetDialog(ctx, dialogID, serviceID)
	if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
		return apperr.Unprocessable("dialog not found")
	}
	if err != nil {
		return fmt.Errorf("get dialog: %w", err)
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
	_, err := s.owners.GetService(ctx, serviceID)
	if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
		return apperr.Unprocessable("service not found")
	}
	if err != nil {
		return fmt.Errorf("get service: %w", err)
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

// cancelOnClose отменяет контекст скачивания, когда тело закрыто.
type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	defer c.cancel()
	return c.ReadCloser.Close()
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

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
