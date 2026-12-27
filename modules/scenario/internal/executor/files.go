package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/google/uuid"
	filesapi "s1_files_api/models"
)

func (r *run) messageFileIDs(value any, text string) ([]string, error) {
	values, literal := value.([]any)
	if !literal {
		resolved, err := r.resolve(value, text)
		if err != nil {
			return nil, err
		}
		values, _ = resolved.([]any)
	}
	if values == nil || (literal && len(values) == 0) {
		return nil, errors.New("send_message fileIds must resolve to an array of UUIDs")
	}
	ids := make([]string, len(values))
	for i, v := range values {
		if literal {
			resolved, err := r.resolve(v, text)
			if err != nil {
				return nil, err
			}
			v = resolved
		}
		s, _ := v.(string)
		id, err := uuid.Parse(s)
		if err != nil || id == uuid.Nil {
			return nil, errors.New("send_message fileIds must contain UUIDs")
		}
		ids[i] = id.String()
	}
	return ids, nil
}

const maxHTTPFile = 20 << 20

var filesHTTPClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (r *run) filesURL(endpoint string) (*url.URL, error) {
	if r.ServiceID == "" || r.Recipient.DialogID == "" {
		return nil, errors.New("HTTP file transfer requires a dialog")
	}
	u, err := url.Parse(os.Getenv("FILES_URL"))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("FILES_URL must be an HTTP(S) base URL")
	}
	return u.JoinPath("internal/files/file", endpoint), nil
}

func (r *run) fileUploadURL(kind, name string) (*url.URL, error) {
	u, err := r.filesURL("upload")
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = "document"
	}
	q := url.Values{"serviceId": {r.ServiceID}, "dialogId": {r.Recipient.DialogID}, "kind": {kind}}
	if name != "" {
		q.Set("name", name)
	}
	u.RawQuery = q.Encode()
	return u, nil
}

func uploadHTTPFile(ctx context.Context, target *url.URL, res *http.Response, result map[string]any) httpOutcome {
	fail := func(err error) httpOutcome { return httpOutcome{port: "error", err: err} }
	if res.ContentLength > maxHTTPFile {
		return fail(errors.New("HTTP file exceeds 20 MiB"))
	}
	body := bufio.NewReader(res.Body)
	if _, err := body.Peek(1); err != nil {
		if errors.Is(err, io.EOF) {
			return fail(errors.New("Empty HTTP file"))
		}
		return httpIOError(ctx, err, "Could not read HTTP file")
	}
	mimeType, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || !strings.Contains(mimeType, "/") {
		mimeType = "application/octet-stream"
	}
	q := target.Query()
	q.Set("mimeType", mimeType)
	target.RawQuery = q.Encode()
	// При превышении лимита прерываем передачу, чтобы хранилище не приняло усечённый файл.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), http.MaxBytesReader(nil, io.NopCloser(body), maxHTTPFile))
	if err != nil {
		return fail(errors.New("Invalid file upload URL"))
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	file, err := saveHTTPFile(req, q.Get("serviceId"), q.Get("dialogId"), filesapi.FileKind(q.Get("kind")), res.ContentLength)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return httpOutcome{port: "timeout", err: errors.New("File upload timed out")}
		}
		return fail(err)
	}
	result["body"] = map[string]any{"id": file.Id, "name": file.Name, "kind": string(file.Kind), "mimeType": file.MimeType, "size": float64(file.Size)}
	return httpOutcome{port: "success"}
}

// После начала загрузки нельзя безопасно повторить создание файла.
func saveHTTPFile(req *http.Request, serviceID, dialogID string, kind filesapi.FileKind, expectedSize int64) (filesapi.FileDto, error) {
	var file filesapi.FileDto
	reply, err := filesHTTPClient.Do(req)
	if err != nil {
		return file, errors.New("File upload failed")
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusCreated {
		return file, fmt.Errorf("File upload returned HTTP %d", reply.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(reply.Body, 16<<10)).Decode(&file); err != nil ||
		file.ServiceId != serviceID || file.DialogId != dialogID || file.Kind != kind ||
		file.Size <= 0 || expectedSize > 0 && file.Size != expectedSize || uuid.Validate(file.Id) != nil || file.Id == uuid.Nil.String() {
		return file, errors.New("Invalid file upload response")
	}
	if file.Size > maxHTTPFile {
		return file, errors.New("HTTP file exceeds 20 MiB")
	}
	return file, nil
}
