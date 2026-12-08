package telegram

import (
	"context"
	"net/url"
)

// File — файл сообщения: фотография, видео, аудио или документ.
type File struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	MimeType string `json:"mime_type"`
	FileName string `json:"file_name"`
}

// FileURL возвращает ссылку, по которой файл можно скачать, в ссылке есть токен бота.
func (c *Client) FileURL(ctx context.Context, token, fileID string) (string, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := c.call(ctx, token, "getFile", map[string]any{"file_id": fileID}, &f); err != nil {
		return "", err
	}
	return c.baseURL + "/file/bot" + url.PathEscape(token) + "/" + f.FilePath, nil
}
