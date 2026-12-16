package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	filesapi "s1_files_api/models"

	"golang.org/x/sync/errgroup"
)

const (
	filesPending = "files_pending"
	maxHTTPFiles = 10
)

type httpFileSource struct {
	Source, Kind, Name string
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
	var jobs []filesapi.ImportFileRequest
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
			address, ok := item.(string)
			if !ok || len(address) > 8192 {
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
			jobs = append(jobs, filesapi.ImportFileRequest{ServiceId: r.ServiceID, DialogId: r.Recipient.DialogID,
				Kind: filesapi.FileKind(rule.Kind), Name: rule.Name, Source: filesapi.FileSource{Url: address}})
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
			data, err := json.Marshal(job)
			if err != nil {
				return err
			}
			req, err := http.NewRequestWithContext(attempt, http.MethodPost, endpoint.String(), bytes.NewReader(data))
			if err != nil {
				return errors.New("Invalid file import URL")
			}
			req.Header.Set("Content-Type", "application/json")
			file, err := saveHTTPFile(req, job.ServiceId, job.DialogId, job.Kind, -1)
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
