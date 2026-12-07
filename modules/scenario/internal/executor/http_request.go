package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"system1/scenario/internal/expressions"
)

const maxHTTPBody = 1 << 20

type httpParameters struct {
	Method  string
	URL     string
	Query   map[string]any
	Headers map[string]any
	Body    *struct {
		Type  string
		Value any
	}
	Response  struct{ Type string }
	TimeoutMS int `json:"timeout_ms"`
	On        map[string]string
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

func (r *run) executeHTTP(ctx context.Context, id, eventText string) (string, error) {
	var params httpParameters
	if err := json.Unmarshal(r.Graph[id].Metadata, &params); err != nil {
		return "", errors.New("Invalid HTTP block metadata")
	}
	timeout := params.TimeoutMS
	if timeout <= 0 || timeout > 10000 {
		timeout = 10000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()

	result, err := performHTTP(ctx, workflowHTTPClient, params, func(source string) (any, error) {
		return r.evaluate(source, eventText, nil)
	})
	port := "success"
	if err != nil {
		port = "error"
		var timeoutError net.Error
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &timeoutError) && timeoutError.Timeout()) {
			port = "timeout"
		}
		result["error"] = err.Error()
	}
	r.Data.Results[id] = result
	target := params.On[port]
	if target == "" && err != nil {
		return "", err
	}
	return target, nil
}

func performHTTP(ctx context.Context, client *http.Client, p httpParameters, eval func(string) (any, error)) (map[string]any, error) {
	result := map[string]any{"status": nil, "body": nil}
	req, err := makeHTTPRequest(ctx, p, eval)
	if err != nil {
		return result, err
	}
	res, err := client.Do(req)
	if err != nil {
		// url.Error can contain query parameters from the request.
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, errors.New("HTTP request failed")
	}
	defer res.Body.Close()

	result["status"] = res.StatusCode
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return result, errors.New("HTTP response status " + strconv.Itoa(res.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxHTTPBody+1))
	if err != nil {
		return result, errors.New("Could not read HTTP response")
	}
	if len(data) > maxHTTPBody {
		return result, errors.New("HTTP response exceeds 1 MiB")
	}
	if p.Response.Type == "text" {
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return result, errors.New("HTTP response is not valid UTF-8 text")
		}
		result["body"] = string(data)
	} else if len(data) > 0 {
		var body any
		if err := json.Unmarshal(data, &body); err != nil {
			return result, errors.New("HTTP response is not valid JSON")
		}
		// PostgreSQL JSONB cannot store U+0000 in a string.
		normalized, err := json.Marshal(body)
		if err != nil || !jsonbText(normalized) {
			return result, errors.New("HTTP response contains an unsupported JSON value")
		}
		result["body"] = body
	}
	return result, nil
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

func makeHTTPRequest(ctx context.Context, p httpParameters, eval func(string) (any, error)) (*http.Request, error) {
	u, err := url.Parse(p.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("HTTP URL must be an absolute HTTPS URL")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("Invalid HTTP URL query")
	}
	for name, parameter := range p.Query {
		value, err := expressions.BindJSON(parameter, eval)
		if err != nil {
			return nil, errors.New("Could not evaluate an HTTP query parameter")
		}
		switch v := value.(type) {
		case string:
			query.Set(name, v)
		case float64:
			query.Set(name, strconv.FormatFloat(v, 'g', -1, 64))
		case bool:
			query.Set(name, strconv.FormatBool(v))
		default:
			return nil, errors.New("HTTP query parameters must be strings, numbers or booleans")
		}
	}
	if len(p.Query) > 0 {
		u.RawQuery = query.Encode()
	}

	var body io.Reader
	if p.Body != nil {
		if p.Body.Type != "json" {
			return nil, errors.New("HTTP body type must be json")
		}
		value, err := expressions.BindJSON(p.Body.Value, eval)
		if err != nil {
			return nil, errors.New("Could not evaluate HTTP body")
		}
		data, err := json.Marshal(value)
		if err != nil || len(data) > maxHTTPBody {
			return nil, errors.New("HTTP body must be JSON of at most 1 MiB")
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, p.Method, u.String(), body)
	if err != nil {
		return nil, errors.New("Invalid HTTP request")
	}
	for name, binding := range p.Headers {
		key := http.CanonicalHeaderKey(name)
		switch key {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Proxy-Authorization":
			return nil, errors.New("HTTP block cannot set a transport header")
		}
		if _, exists := req.Header[key]; exists {
			return nil, errors.New("Duplicate HTTP header")
		}
		value, err := expressions.BindJSON(binding, eval)
		text, ok := value.(string)
		if err != nil || !ok {
			return nil, errors.New("HTTP header values must be strings")
		}
		req.Header.Set(key, text)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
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
	for _, addr := range addresses {
		addr = addr.Unmap()
		if !isPublicHTTPAddress(addr) {
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("Could not connect to a public HTTP address")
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
