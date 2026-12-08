package service

import (
	"context"
	"io"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
)

// Files — вызовы файлового сервиса, которые нужны шлюзу.
type Files interface {
	ImportFile(ctx context.Context, req filesapi.ImportFileRequest) (filesapi.FileDto, error)
	GetFile(ctx context.Context, id, serviceID uuid.UUID) (filesapi.FileDto, error)
	GetFileContent(ctx context.Context, id, serviceID uuid.UUID) (io.ReadCloser, error)
}
