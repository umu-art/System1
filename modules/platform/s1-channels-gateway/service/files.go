package service

import (
	"context"
	"io"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
)

type Files interface {
	ImportFile(ctx context.Context, req filesapi.ImportFileRequest) (filesapi.FileDto, error)
	GetFileContent(ctx context.Context, id, serviceID uuid.UUID) (io.ReadCloser, error)
}
