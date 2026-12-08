package service

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
)

const (
	// sniffLen — сколько первых байт смотрит http.DetectContentType.
	sniffLen    = 512
	octetStream = "application/octet-stream"
)

// detectMime выбирает MIME-тип скачанного файла: тип из запроса, затем конкретный Content-Type источника, затем тип по первым байтам.
func detectMime(declared, sourceType string, body io.Reader) (string, io.Reader, error) {
	if declared != "" {
		return declared, body, nil
	}
	if t, _, err := mime.ParseMediaType(sourceType); err == nil && t != octetStream {
		return sourceType, body, nil
	}
	br := bufio.NewReaderSize(body, sniffLen)
	head, err := br.Peek(sniffLen)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", nil, err
	}
	return http.DetectContentType(head), br, nil
}
