package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
	"system1/platform/s1-files/store/sqlc"
)

// ListDialog возвращает страницу файлов диалога, новые первыми.
func (s *File) ListDialog(ctx context.Context, serviceID, dialogID uuid.UUID, page, size int32) (filesapi.FilePageDto, error) {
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
