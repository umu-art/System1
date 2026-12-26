package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"system1/scenario/internal/expressions"
)

const (
	maxHTTPBody          = 1 << 20
	defaultHTTPTimeoutMS = 10000
	maxHTTPTimeoutMS     = 120000
	externalFetchHeader  = "X-S1-External-Fetch"
	externalFetchValue   = "s1-workflow-engine"
)

type httpParameters struct {
	Method     string
	URL        string
	Query      map[string]any
	PathParams map[string]any `json:"path_params"`
	Headers    map[string]any
	Body       *struct {
		Type  string
		Value any
	}
	Response struct {
		Type, Kind, Name string
		Files            []httpFileSource
	}
	secrets   map[string]string
	fileBody  *httpFileBody
	uploadURL *url.URL
	TimeoutMS int `json:"timeout_ms"`
	On        map[string]string
	OnError   string
	Retry     httpRetry
}

var workflowHTTPClient = &http.Client{
	Transport: &http.Transport{
		DialContext:            dialPublicHTTP,
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 64 << 10,
		TLSHandshakeTimeout:    10 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (r *run) executeHTTP(ctx context.Context, id, eventText string, alreadyStarted bool, reserve reserveHTTPAttempt) (string, string, error) {
	var params httpParameters
	if err := json.Unmarshal(r.Graph[id].Metadata, &params); err != nil {
		err := errors.New("Invalid HTTP block metadata")
		result := emptyHTTPResult()
		result["error"] = err.Error()
		r.Data.Results[id] = result
		if params.OnError != "" {
			return params.OnError, "error", nil
		}
		return "", "error", err
	}

	// An expired lease cannot tell us whether the provider already accepted the request.
	result, outcome := emptyHTTPResult(), httpOutcome{
		port: "error", err: errors.New("HTTP attempt was interrupted before its result was saved"),
	}
	if !alreadyStarted {
		if ctx.Err() != nil {
			outcome = httpIOError(ctx, ctx.Err(), "HTTP request interrupted")
		} else {
			result, outcome = r.requestHTTP(ctx, params, eventText, reserve)
		}
	}
	if outcome.port == "success" && len(params.Response.Files) > 0 {
		r.Data.Results[id] = result
		return "", filesPending, nil
	}
	next, err := r.finishHTTP(id, params.On, result, outcome.port, outcome.err)
	if err != nil && params.OnError != "" {
		return params.OnError, outcome.port, nil
	}
	return next, outcome.port, err
}

type httpOutcome struct {
	port       string
	err        error
	retryable  bool
	retryAfter time.Duration
}

func (r *run) finishHTTP(id string, targets map[string]string, result map[string]any, port string, err error) (string, error) {
	if err != nil {
		result["error"] = err.Error()
		r.logHTTPFailure(id, port, result, err)
	}
	r.Data.Results[id] = result
	target := targets[port]
	if target == "" && err != nil {
		return "", err
	}
	return target, nil
}

func (r *run) logHTTPFailure(id, port string, result map[string]any, err error) {
	attrs := []slog.Attr{
		slog.String("run_id", r.ID),
		slog.String("block_id", id),
		slog.String("block_type", r.Graph[id].Type),
		slog.String("port", port),
		slog.String("reason", err.Error()),
	}
	var transport *httpIOFailure
	if errors.As(err, &transport) {
		attrs = append(attrs, slog.String("transport", transport.kind))
	}
	for _, field := range []struct{ key, name string }{{"status", "http_status"}, {"attempts", "attempts"}, {"checks", "checks"}} {
		if value := result[field.key]; value != nil {
			attrs = append(attrs, slog.Any(field.name, value))
		}
	}
	slog.LogAttrs(context.Background(), slog.LevelWarn, "workflow HTTP step failed", attrs...)
}

var (
	errHTTPNoPublicAddress = errors.New("HTTP host has no public IP address")
	errHTTPConnection      = errors.New("Could not connect to a public HTTP address")
)

func (r *run) requestHTTP(ctx context.Context, params httpParameters, eventText string, reserve reserveHTTPAttempt) (map[string]any, httpOutcome) {
	var err error
	if params.Response.Type == "file" {
		params.uploadURL, err = r.fileUploadURL(params.Response.Kind, params.Response.Name)
	} else if len(params.Response.Files) > 0 {
		_, err = r.filesURL("import")
	}
	if err != nil {
		return emptyHTTPResult(), httpOutcome{port: "error", err: err}
	}
	eval := func(source string) (any, error) { return r.evaluate(source, eventText, nil) }
	req, err := r.makeHTTPRequest(ctx, &params, eval)
	if err != nil {
		return emptyHTTPResult(), httpOutcome{port: "error", err: err}
	}
	return performHTTP(ctx, workflowHTTPClient, req, params, reserve)
}

func emptyHTTPResult() map[string]any {
	return map[string]any{"status": nil, "body": nil}
}

func readHTTP(ctx context.Context, client *http.Client, req *http.Request, p httpParameters, result map[string]any) httpOutcome {
	if p.fileBody != nil {
		if err := p.fileBody.open(ctx, req); err != nil {
			if ctx.Err() != nil {
				return httpIOError(ctx, ctx.Err(), "Could not read request file")
			}
			return httpOutcome{port: "error", err: err}
		}
	}
	res, err := client.Do(req)
	if err != nil {
		// The client error can include the full URL, including private query values.
		return httpIOError(ctx, err, "HTTP request failed")
	}
	defer res.Body.Close()

	result["status"] = float64(res.StatusCode)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		result["body"] = httpErrorBody(res, p.secrets)
		return httpOutcome{port: "error", err: errors.New("HTTP response status " + strconv.Itoa(res.StatusCode)), retryable: transientHTTPStatus(res.StatusCode), retryAfter: retryAfter(res.Header.Get("Retry-After"), time.Now())}
	}
	if p.uploadURL != nil {
		return uploadHTTPFile(ctx, p.uploadURL, res, result)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxHTTPBody+1))
	if err != nil {
		return httpIOError(ctx, err, "Could not read HTTP response")
	}
	if len(data) > maxHTTPBody {
		return httpOutcome{port: "error", err: errors.New("HTTP response exceeds 1 MiB")}
	}
	if p.Response.Type == "text" {
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return httpOutcome{port: "error", err: errors.New("HTTP response is not valid UTF-8 text")}
		}
		result["body"] = sanitizeHTTPBody(string(data), p.secrets, false)
	} else if len(data) > 0 {
		var body any
		if err := json.Unmarshal(data, &body); err != nil {
			return httpOutcome{port: "error", err: errors.New("HTTP response is not valid JSON")}
		}
		// PostgreSQL JSONB cannot store U+0000 in a string.
		normalized, err := json.Marshal(body)
		if err != nil || !jsonbText(normalized) {
			return httpOutcome{port: "error", err: errors.New("HTTP response contains an unsupported JSON value")}
		}
		result["body"] = sanitizeHTTPBody(body, p.secrets, false)
	}
	return httpOutcome{port: "success"}
}

func jsonbText(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] == '\\' {
			if bytes.HasPrefix(data[i+1:], []byte("u0000")) {
				return false
			}
			i++
		}
	}
	return true
}

func setHTTPField(fields url.Values, name string, value any) error {
	switch v := value.(type) {
	case string:
		fields.Set(name, v)
	case float64:
		fields.Set(name, strconv.FormatFloat(v, 'g', -1, 64))
	case bool:
		fields.Set(name, strconv.FormatBool(v))
	default:
		return errors.New("HTTP parameters must be strings, numbers or booleans")
	}
	return nil
}

func (r *run) makeHTTPRequest(ctx context.Context, p *httpParameters, eval func(string) (any, error)) (*http.Request, error) {
	u, err := url.Parse(p.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("HTTP URL must be an absolute HTTPS URL")
	}
	if err := bindHTTPPath(u, p.PathParams, eval); err != nil {
		return nil, err
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("Invalid HTTP URL query")
	}
	p.secrets = make(map[string]string)
	var credentialErr error
	resolve := func(name string) (string, error) {
		if v, ok := p.secrets[name]; ok {
			return v, nil
		}
		value, err := resolveHTTPCredential(ctx, r.ServiceID, credentialOrigin(u), name)
		if err != nil {
			credentialErr = err
		} else {
			p.secrets[name] = value
		}
		return value, err
	}
	bindingError := func(message string) error {
		if credentialErr != nil {
			return credentialErr
		}
		return errors.New(message)
	}
	for name, parameter := range p.Query {
		value, err := expressions.BindHTTP(parameter, eval, resolve)
		if err != nil {
			return nil, bindingError("Could not evaluate an HTTP query parameter")
		}
		if err := setHTTPField(query, name, value); err != nil {
			return nil, err
		}
	}
	if len(p.Query) > 0 {
		u.RawQuery = query.Encode()
	}

	var body io.Reader
	if p.Body != nil {
		var value any
		switch p.Body.Type {
		case "file":
			value, err = expressions.BindHTTP(p.Body.Value, eval, nil)
		case "multipart":
			data, _ := p.Body.Value.(map[string]any)
			fields, e := expressions.BindHTTP(data["fields"], eval, resolve)
			if e != nil {
				return nil, bindingError("Could not evaluate multipart fields")
			}
			var files any
			files, err = expressions.BindHTTP(data["files"], eval, nil)
			value = map[string]any{"fields": fields, "files": files}
		default:
			value, err = expressions.BindHTTP(p.Body.Value, eval, resolve)
		}
		if err != nil {
			return nil, bindingError("Could not evaluate HTTP body")
		}
		switch p.Body.Type {
		case "json":
			data, err := json.Marshal(value)
			if err != nil || len(data) > maxHTTPBody {
				return nil, errors.New("HTTP body must be JSON of at most 1 MiB")
			}
			body = bytes.NewReader(data)
		case "form":
			fields, _ := value.(map[string]any)
			if len(fields) == 0 || len(fields) > 64 {
				return nil, errors.New("HTTP form requires 1 to 64 fields")
			}
			form := url.Values{}
			for name, v := range fields {
				if err := setHTTPField(form, name, v); err != nil {
					return nil, err
				}
			}
			data := form.Encode()
			if len(data) > maxHTTPBody {
				return nil, errors.New("HTTP form exceeds 1 MiB")
			}
			body = strings.NewReader(data)
		case "file", "multipart":
			p.fileBody, err = r.prepareFileBody(ctx, *p, value)
			if err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("Invalid HTTP body type")
		}
	}
	req, err := http.NewRequestWithContext(ctx, p.Method, u.String(), body)
	if err != nil {
		return nil, errors.New("Invalid HTTP request")
	}
	for name, binding := range p.Headers {
		key := http.CanonicalHeaderKey(name)
		switch key {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Proxy-Authorization", externalFetchHeader:
			return nil, errors.New("HTTP block cannot set a transport header")
		}
		if _, exists := req.Header[key]; exists {
			return nil, errors.New("Duplicate HTTP header")
		}
		if key == "Content-Type" && p.Body != nil && p.Body.Type == "form" {
			return nil, errors.New("Content-Type for form requests is set automatically")
		}
		value, err := expressions.BindHTTP(binding, eval, resolve)
		text, ok := value.(string)
		if err != nil || !ok {
			return nil, bindingError("HTTP header values must be strings")
		}
		req.Header.Set(key, text)
	}
	if p.Body != nil && p.Body.Type == "form" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(externalFetchHeader, externalFetchValue)
	return req, nil
}

// Path parameters replace whole segments. Their values never change the origin or query.
func bindHTTPPath(u *url.URL, params map[string]any, eval func(string) (any, error)) error {
	segments := strings.Split(u.EscapedPath(), "/")
	used := make(map[string]bool, len(params))
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "%7B") || !strings.HasSuffix(segment, "%7D") {
			continue
		}
		key := segment[3 : len(segment)-3]
		binding, exists := params[key]
		if !exists {
			return errors.New("Missing HTTP path parameter")
		}
		value, err := expressions.BindHTTP(binding, eval, nil)
		if err != nil {
			return errors.New("Could not evaluate an HTTP path parameter")
		}
		text, ok := value.(string)
		if !ok || text == "" || text == "." || text == ".." {
			return errors.New("HTTP path parameter must be a nonempty string other than dot segments")
		}
		segments[i] = url.PathEscape(text)
		used[key] = true
	}
	if len(used) != len(params) {
		return errors.New("HTTP path parameter must match a URL segment in braces")
	}
	if len(used) != 0 {
		u.RawPath = strings.Join(segments, "/")
		u.Path, _ = url.PathUnescape(u.RawPath)
	}
	return nil
}

func dialPublicHTTP(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	var publicAddress bool
	for _, addr := range addresses {
		addr = addr.Unmap()
		if !isPublicHTTPAddress(addr) {
			continue
		}
		publicAddress = true
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	if !publicAddress {
		return nil, errHTTPNoPublicAddress
	}
	return nil, errHTTPConnection
}

var nonPublicHTTPRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var publicIPv6Range = netip.MustParsePrefix("2000::/3")

func isPublicHTTPAddress(addr netip.Addr) bool {
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !publicIPv6Range.Contains(addr)) {
		return false
	}
	for _, reserved := range nonPublicHTTPRanges {
		if reserved.Contains(addr) {
			return false
		}
	}
	return true
}
