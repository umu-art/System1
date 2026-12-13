package executor

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

const maxHTTPErrorBody = 64 << 10

// An unreadable error body must not change the provider's status or retry policy.
func httpErrorBody(res *http.Response, secrets map[string]string) any {
	if res.StatusCode < 400 || res.StatusCode >= 600 || res.ContentLength > maxHTTPErrorBody {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxHTTPErrorBody+1))
	if err != nil || len(data) == 0 || len(data) > maxHTTPErrorBody || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	var body any
	switch {
	case media == "", media == "text/plain", media == "application/json", strings.HasSuffix(media, "+json"):
		if json.Unmarshal(data, &body) != nil {
			if media != "text/plain" && media != "" {
				return nil
			}
			body = string(data)
		}
	default:
		return nil
	}
	body = sanitizeHTTPBody(body, secrets, true)
	normalized, err := json.Marshal(body)
	if err != nil || !jsonbText(normalized) {
		return nil
	}
	return body
}

// Inspect decoded strings, including keys, so JSON escaping cannot hide an
// echoed credential. A provider can also echo a URL or an encoded form field.
func sanitizeHTTPBody(body any, secrets map[string]string, failure bool) any {
	if !failure && len(secrets) == 0 {
		return body
	}
	var patterns []string
	for _, value := range secrets {
		if value == "" {
			continue
		}
		quoted, _ := json.Marshal(value)
		for _, pattern := range []string{value, url.QueryEscape(value), url.PathEscape(value), string(quoted[1 : len(quoted)-1])} {
			patterns = append(patterns, pattern, "[REDACTED]")
		}
	}
	mask := strings.NewReplacer(patterns...)
	var clean func(any) any
	clean = func(v any) any {
		switch x := v.(type) {
		case string:
			if mask.Replace(x) != x {
				return "[REDACTED]"
			}
		case []any:
			for i, item := range x {
				x[i] = clean(item)
			}
		case map[string]any:
			for key, item := range x {
				if mask.Replace(key) != key {
					delete(x, key)
					continue
				}
				if failure {
					switch strings.ToLower(key) {
					case "authorization", "password", "secret", "client_secret", "token", "access_token", "refresh_token", "id_token", "api_key", "apikey", "x-api-key", "cookie", "set-cookie":
						x[key] = "[REDACTED]"
						continue
					}
				}
				x[key] = clean(item)
			}
		}
		return v
	}
	return clean(body)
}
