package service

import (
	"context"
	"fmt"
	"log/slog"
	"unicode/utf8"

	"github.com/google/uuid"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/s1-channels-gateway/telegram"
)

const (
	// telegramMaxUploadSize — самый большой файл, который бот может отправить.
	telegramMaxUploadSize = 50 << 20
	// telegramMaxPhotoSize — самая большая фотография, больший файл бот отправляет документом.
	telegramMaxPhotoSize = 10 << 20
	// telegramMaxCaption — самая длинная подпись к файлу в символах.
	telegramMaxCaption = 1024
)

// sendReply отправляет ответ: только текст одним сообщением, файлы — каждый своим сообщением по порядку.
// Текст становится подписью первого файла, а если для подписи он слишком длинный, уходит отдельным сообщением перед файлами.
// Возвращает ID первого отправленного сообщения.
func (o *Outbound) sendReply(ctx context.Context, log *slog.Logger, token string, r reply) (int64, error) {
	sendText := func() (int64, error) { return o.tg.SendMessage(ctx, token, r.chatID, r.text) }
	if len(r.fileIDs) == 0 {
		return o.withRetry(ctx, log, sendText)
	}
	var first int64
	caption := r.text
	if utf8.RuneCountInString(r.text) > telegramMaxCaption {
		id, err := o.withRetry(ctx, log, sendText)
		if err != nil {
			return 0, err
		}
		first, caption = id, ""
	}
	for _, fileID := range r.fileIDs {
		id, err := o.withRetry(ctx, log, func() (int64, error) {
			return o.sendFile(ctx, token, r.chatID, r.serviceID, fileID, caption)
		})
		if err != nil {
			return 0, err
		}
		if first == 0 {
			first = id
		}
		caption = ""
	}
	return first, nil
}

// sendFile берёт файл из файлового сервиса и потоком отправляет его в чат.
func (o *Outbound) sendFile(ctx context.Context, token string, chatID int64, serviceID, fileID uuid.UUID, caption string) (int64, error) {
	f, err := o.files.GetFile(ctx, fileID, serviceID)
	if err != nil {
		return 0, err
	}
	if f.Size > telegramMaxUploadSize {
		return 0, apperr.Invalid(fmt.Sprintf("file %s is too large: %d bytes", fileID, f.Size))
	}
	kind := string(f.Kind)
	if f.Kind == filesapi.FILEKIND_PHOTO && f.Size > telegramMaxPhotoSize {
		kind = telegram.FileDocument
	}
	body, err := o.files.GetFileContent(ctx, fileID, serviceID)
	if err != nil {
		return 0, err
	}
	defer func() { _ = body.Close() }()
	return o.tg.SendFile(ctx, token, chatID, telegram.OutFile{Kind: kind, Name: f.Name, MimeType: f.MimeType, Body: body}, caption)
}

func parseFileIDs(values []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(values))
	for i, v := range values {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}
