package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/telegram"
)

// telegramMaxFileSize — самый большой файл, который бот может скачать через getFile.
const telegramMaxFileSize = 20 << 20

// attachment — файл входящего сообщения.
type attachment struct {
	kind filesapi.FileKind
	file telegram.File
}

// attachmentOf возвращает файл сообщения, у фотографии берётся самый большой размер.
func attachmentOf(m *telegram.Message) *attachment {
	switch {
	case len(m.Photo) > 0:
		return &attachment{kind: filesapi.FILEKIND_PHOTO, file: m.Photo[len(m.Photo)-1]}
	case m.Video != nil:
		return &attachment{kind: filesapi.FILEKIND_VIDEO, file: *m.Video}
	case m.Audio != nil:
		return &attachment{kind: filesapi.FILEKIND_AUDIO, file: *m.Audio}
	case m.Document != nil:
		return &attachment{kind: filesapi.FILEKIND_DOCUMENT, file: *m.Document}
	default:
		return nil
	}
}

// tooLarge — бот не сможет скачать файл, размер неизвестен, если Telegram его не передал.
func (a *attachment) tooLarge() bool {
	return a.file.FileSize > telegramMaxFileSize
}

// importFile скачивает файл сообщения в файловый сервис как файл диалога и возвращает его id.
func (s *Inbound) importFile(ctx context.Context, token string, serviceID, dialogID uuid.UUID, a *attachment) (string, error) {
	link, err := s.tg.FileURL(ctx, token, a.file.FileID)
	var te *telegram.Error
	if errors.As(err, &te) && te.Code < http.StatusInternalServerError && te.Code != http.StatusTooManyRequests {
		return "", apperr.Wrap(apperr.KindInvalid, "get file url", err)
	}
	if err != nil {
		return "", fmt.Errorf("get file url: %w", err)
	}
	dto, err := s.files.ImportFile(ctx, filesapi.ImportFileRequest{
		ServiceId: serviceID.String(),
		DialogId:  dialogID.String(),
		Source:    filesapi.FileSource{Url: link},
		Kind:      a.kind,
		MimeType:  a.file.MimeType,
		Name:      a.file.FileName,
	})
	if err != nil {
		return "", err
	}
	return dto.Id, nil
}
