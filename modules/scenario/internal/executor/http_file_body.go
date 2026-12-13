package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type httpFilePart struct {
	prefix []byte
	url    string
	size   int64
}

type httpFileBody struct {
	contentType string
	parts       []httpFilePart
	tail        []byte
	size        int64
}

func (r *run) prepareFileBody(ctx context.Context, p httpParameters, value any) (*httpFileBody, error) {
	switch p.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return nil, errors.New("File requests require POST, PUT or PATCH")
	}
	for name := range p.Headers {
		if strings.EqualFold(name, "Content-Type") {
			return nil, errors.New("Content-Type for file requests is set automatically")
		}
	}
	endpoint, err := r.filesURL("content")
	if err != nil {
		return nil, err
	}
	db, ok := ctx.Value(credentialDBKey{}).(rowQuerier)
	if !ok {
		return nil, errors.New("File metadata unavailable")
	}

	files := map[string]any{"": value}
	var envelope bytes.Buffer
	var form *multipart.Writer
	body := &httpFileBody{}
	if p.Body.Type == "multipart" {
		data, _ := value.(map[string]any)
		files, _ = data["files"].(map[string]any)
		fields, _ := data["fields"].(map[string]any)
		form = multipart.NewWriter(&envelope)
		body.contentType = form.FormDataContentType()
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			switch fields[field].(type) {
			case string, float64, bool:
			default:
				return nil, errors.New("Multipart fields must be strings, numbers or booleans")
			}
			text := fmt.Sprint(fields[field])
			if field == "" || strings.ContainsAny(field, "\r\n") || len(text) > maxHTTPBody-envelope.Len() ||
				form.WriteField(field, text) != nil || envelope.Len() > maxHTTPBody {
				return nil, errors.New("Invalid multipart fields or fields exceed 1 MiB")
			}
		}
	}
	for _, field := range slices.Sorted(maps.Keys(files)) {
		values, list := files[field].([]any)
		if !list {
			values = []any{files[field]}
		}
		if (form == nil && list) || (form != nil && field == "") || len(values) == 0 || len(body.parts)+len(values) > maxHTTPFiles {
			return nil, errors.New("Invalid HTTP file list")
		}
		for _, v := range values {
			raw, _ := v.(string)
			id, err := uuid.Parse(raw)
			if err != nil || id == uuid.Nil {
				return nil, errors.New("HTTP file ID must be a UUID")
			}
			var name, contentType string
			var part httpFilePart
			err = db.QueryRow(ctx, `SELECT COALESCE(name, ''), mime_type, size
				FROM files.files
				WHERE id = $1 AND service_id = $2 AND (dialog_id IS NULL OR dialog_id = $3) AND NOT removed`,
				id, r.ServiceID, r.Recipient.DialogID).Scan(&name, &contentType, &part.size)
			if err != nil {
				return nil, errors.New("HTTP request file is unavailable in this dialog")
			}
			if part.size <= 0 || part.size > maxHTTPFile-body.size {
				return nil, errors.New("HTTP request files must be nonempty and total at most 20 MiB")
			}
			body.size += part.size
			endpoint.RawQuery = url.Values{"id": {id.String()}, "serviceId": {r.ServiceID}}.Encode()
			part.url = endpoint.String()
			media, _, err := mime.ParseMediaType(contentType)
			if err != nil || !strings.Contains(media, "/") {
				media = "application/octet-stream"
			}
			if form == nil {
				body.contentType = media
			} else {
				name = path.Base(strings.ReplaceAll(name, "\\", "/"))
				if name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\r\n") {
					name = "file"
					if ext, _ := mime.ExtensionsByType(media); len(ext) > 0 {
						name += ext[0]
					}
				}
				disposition := mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": name})
				if _, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {disposition}, "Content-Type": {media}}); err != nil {
					return nil, err
				}
				// Храним только разделители и заголовки. Сами файлы читаются из s1-files при отправке.
				part.prefix = envelope.Bytes()
				envelope = bytes.Buffer{}
			}
			body.parts = append(body.parts, part)
		}
	}
	if len(body.parts) == 0 {
		return nil, errors.New("HTTP file body requires at least one file")
	}
	if form != nil {
		if err := form.Close(); err != nil {
			return nil, err
		}
		body.tail = envelope.Bytes()
	}
	return body, nil
}

type requestFileStreams struct {
	io.Reader
	streams []io.ReadCloser
}

func (b *requestFileStreams) Close() error {
	var err error
	for _, s := range b.streams {
		err = errors.Join(err, s.Close())
	}
	return err
}

// Открываем потоки заново на каждой разрешённой попытке, до первого байта внешнего запроса.
func (b *httpFileBody) open(ctx context.Context, req *http.Request) error {
	body := &requestFileStreams{}
	var readers []io.Reader
	length := b.size + int64(len(b.tail))
	for _, part := range b.parts {
		get, err := http.NewRequestWithContext(ctx, http.MethodGet, part.url, nil)
		if err != nil {
			_ = body.Close()
			return errors.New("Invalid file content URL")
		}
		get.Header.Set("Accept-Encoding", "identity")
		res, err := filesHTTPClient.Do(get)
		if err != nil {
			_ = body.Close()
			return errors.New("Could not read HTTP request file")
		}
		body.streams = append(body.streams, res.Body)
		if res.StatusCode != http.StatusOK || res.ContentLength != part.size {
			_ = body.Close()
			return errors.New("File service returned unexpected status or file size")
		}
		readers = append(readers, bytes.NewReader(part.prefix), res.Body)
		length += int64(len(part.prefix))
	}
	body.Reader = io.MultiReader(append(readers, bytes.NewReader(b.tail))...)
	req.Body = body
	req.ContentLength = length
	req.Header.Set("Content-Type", b.contentType)
	return nil
}
