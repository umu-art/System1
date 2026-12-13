package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"golang.org/x/sync/errgroup"
)

const (
	filesPending     = "files_pending"
	maxResponseFiles = 10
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
	type download struct {
		req    *http.Request
		params httpParameters
	}
	var jobs []download
	for _, rule := range p.Response.Files {
		value, err := r.evaluate(rule.Source, text, map[string]any{"response": result})
		if err != nil {
			return nil, errors.New("Could not evaluate HTTP file source")
		}
		items, ok := value.([]any)
		if !ok {
			items = []any{value}
		}
		if len(jobs)+len(items) > maxResponseFiles {
			return nil, errors.New("HTTP response contains more than 10 files")
		}
		for _, item := range items {
			address, ok := item.(string)
			if !ok || len(address) > 8192 {
				return nil, errors.New("HTTP file source must return an HTTPS URL or a list of URLs")
			}
			// Ссылки из ответа могут вести на другой домен. Заголовки и секреты провайдера туда не передаём.
			params := httpParameters{Method: http.MethodGet, URL: address, TimeoutMS: p.TimeoutMS}
			params.uploadURL, err = r.fileUploadURL(rule.Kind, rule.Name)
			if err != nil {
				return nil, err
			}
			req, err := makeHTTPRequest(ctx, params, r.ServiceID, nil)
			if err != nil {
				return nil, errors.New("Invalid HTTPS file URL")
			}
			jobs = append(jobs, download{req, params})
		}
	}
	ids := make([]any, len(jobs))
	group, work := errgroup.WithContext(ctx)
	group.SetLimit(3)
	for i, job := range jobs {
		group.Go(func() error {
			file, outcome := performHTTP(work, workflowHTTPClient, job.req, job.params)
			if outcome.port == "timeout" {
				return fmt.Errorf("HTTP file %d: %w", i+1, context.DeadlineExceeded)
			}
			if outcome.err != nil {
				return fmt.Errorf("HTTP file %d: %w", i+1, outcome.err)
			}
			ids[i] = file["body"].(map[string]any)["id"]
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return ids, nil
}
