package executor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	filesapi "s1_files_api/models"

	"golang.org/x/sync/errgroup"
)

const (
	filesPending = "files_pending"
	maxHTTPFiles = 10
)

type httpFileSource struct {
	Source, Kind, Name, Encoding, MimeType string
}

type httpFileJob struct {
	target       string
	kind         filesapi.FileKind
	data         []byte
	contentType  string
	expectedSize int64
}

func (r *run) base64FileJob(rule httpFileSource, encoded string) (httpFileJob, error) {
	if rule.MimeType == "" {
		return httpFileJob{}, errors.New("Base64 files require mimeType")
	}
	if len(encoded) > maxHTTPBody {
		return httpFileJob{}, errors.New("Base64 file source exceeds 1 MiB")
	}
	encoding := base64.StdEncoding.Strict()
	if !strings.Contains(encoded, "=") {
		encoding = base64.RawStdEncoding.Strict()
	}
	data, err := encoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return httpFileJob{}, errors.New("Invalid or empty Base64 file")
	}
	target, err := r.fileUploadURL(rule.Kind, rule.Name)
	if err != nil {
		return httpFileJob{}, err
	}
	q := target.Query()
	q.Set("mimeType", rule.MimeType)
	target.RawQuery = q.Encode()
	return httpFileJob{target: target.String(), kind: filesapi.FileKind(rule.Kind), data: data, contentType: "application/octet-stream", expectedSize: int64(len(data))}, nil
}

func (r *run) executeHTTPFiles(ctx context.Context, id, text string, alreadyStarted bool) (string, string, error) {
	var p httpParameters
	var err error
	if r.Graph[id].Type == "poll_http" {
		var poll httpPollParameters
		poll, err = r.pollParameters(id)
		p = poll.Request
		p.On = poll.On
	} else {
		err = json.Unmarshal(r.Graph[id].Metadata, &p)
	}
	result, _ := r.Data.Results[id].(map[string]any)
	if result == nil || err != nil || len(p.Response.Files) == 0 {
		err = errors.New("Invalid saved HTTP file request")
		r.Data.Results[id] = map[string]any{"error": err.Error()}
		return "", "error", err
	}
	port := "error"
	if alreadyStarted {
		err = errors.New("File download was interrupted before its result was saved")
	} else {
		var ids []any
		ids, err = r.downloadHTTPFiles(ctx, p, text, result)
		if err == nil {
			result["fileIds"] = ids
			port = "success"
		} else if errors.Is(err, context.DeadlineExceeded) {
			port = "timeout"
		}
	}
	next, err := r.finishHTTP(id, p.On, result, port, err)
	if err != nil && p.OnError != "" {
		return p.OnError, port, nil
	}
	return next, port, err
}

func (r *run) downloadHTTPFiles(ctx context.Context, p httpParameters, text string, result map[string]any) ([]any, error) {
	endpoint, err := r.filesURL("import")
	if err != nil {
		return nil, err
	}
	var jobs []httpFileJob
	for _, rule := range p.Response.Files {
		value, err := r.evaluate(rule.Source, text, map[string]any{"response": result})
		if err != nil {
			return nil, errors.New("Could not evaluate HTTP file source")
		}
		items, ok := value.([]any)
		if !ok {
			items = []any{value}
		}
		if len(jobs)+len(items) > maxHTTPFiles {
			return nil, errors.New("HTTP response contains more than 10 files")
		}
		if rule.Kind == "" {
			rule.Kind = "document"
		}
		for _, item := range items {
			source, ok := item.(string)
			if !ok {
				return nil, errors.New("HTTP file source must return a string or a list of strings")
			}
			if rule.Encoding == "base64" {
				job, err := r.base64FileJob(rule, source)
				if err != nil {
					return nil, err
				}
				jobs = append(jobs, job)
				continue
			}
			if rule.Encoding != "" && rule.Encoding != "url" {
				return nil, errors.New("Unsupported HTTP file encoding")
			}
			address := source
			if len(address) > 8192 {
				return nil, errors.New("HTTP file source must return an HTTPS URL or a list of URLs")
			}
			u, err := url.Parse(address)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				return nil, errors.New("Invalid HTTPS file URL")
			}
			// Проверяем исходный адрес до передачи ссылки. Дальнейшие запросы выполняет s1-files.
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || len(addresses) == 0 {
				return nil, errHTTPNoPublicAddress
			}
			for _, ip := range addresses {
				if !isPublicHTTPAddress(ip.Unmap()) {
					return nil, errHTTPNoPublicAddress
				}
			}
			data, err := json.Marshal(filesapi.ImportFileRequest{ServiceId: r.ServiceID, DialogId: r.Recipient.DialogID,
				Kind: filesapi.FileKind(rule.Kind), Name: rule.Name, Source: filesapi.FileSource{Url: address}})
			if err != nil {
				return nil, err
			}
			jobs = append(jobs, httpFileJob{target: endpoint.String(), kind: filesapi.FileKind(rule.Kind), data: data, contentType: "application/json", expectedSize: -1})
		}
	}
	ids := make([]any, len(jobs))
	group, work := errgroup.WithContext(ctx)
	group.SetLimit(3)
	for i, job := range jobs {
		group.Go(func() error {
			timeout := p.TimeoutMS
			if timeout <= 0 {
				timeout = defaultHTTPTimeoutMS
			} else if timeout > maxHTTPTimeoutMS {
				timeout = maxHTTPTimeoutMS
			}
			attempt, cancel := context.WithTimeout(work, time.Duration(timeout)*time.Millisecond)
			defer cancel()
			req, err := http.NewRequestWithContext(attempt, http.MethodPost, job.target, bytes.NewReader(job.data))
			if err != nil {
				return errors.New("Invalid file service URL")
			}
			req.Header.Set("Content-Type", job.contentType)
			file, err := saveHTTPFile(req, r.ServiceID, r.Recipient.DialogID, job.kind, job.expectedSize)
			if attempt.Err() != nil {
				return attempt.Err()
			}
			if err != nil {
				return fmt.Errorf("HTTP file %d: %w", i+1, err)
			}
			ids[i] = file.Id
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return ids, nil
}
