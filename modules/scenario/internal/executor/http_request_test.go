package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHTTPBlockSendsConfiguredRequestAndBranches(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/echo":
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if req.Method != "POST" || req.URL.Query().Get("fixed") != "1" ||
				req.URL.Query().Get("message") != "Привет & мир" ||
				req.Header.Get("Authorization") != "Bearer demo-token" ||
				req.Header.Get(externalFetchHeader) != externalFetchValue ||
				req.Header.Get("Content-Type") != "application/json" || body["text"] != "Привет & мир" {
				t.Error("request did not match the HTTP block configuration")
			}
			fmt.Fprint(w, `{"ok":true}`)
		case "/failure":
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "provider details")
		case "/invalid":
			fmt.Fprint(w, "invalid JSON")
		case "/slow":
			select {
			case <-req.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		default:
			t.Errorf("unexpected path %s", req.URL.Path)
		}
	}))
	defer server.Close()
	setHTTPTestClient(t, server.Client())

	for _, tc := range []struct {
		path, target string
		status       any
	}{
		{"/echo", "done", float64(200)},
		{"/failure", "failed", float64(400)},
		{"/invalid", "failed", float64(200)},
		{"/slow", "timed_out", nil},
	} {
		t.Run(tc.path, func(t *testing.T) {
			timeout := 2000
			if tc.path == "/slow" {
				timeout = 100
			}
			meta := fmt.Sprintf(`{
			  "method": "POST", "url": %q,
			  "query": {"message":{"$cel":"event.text"}},
			  "headers": {"Authorization":"Bearer demo-token"},
			  "body": {"type":"json","value":{"text":{"$cel":"event.text"}}},
			  "response": {"type":"json"}, "timeout_ms":%d,
			  "on":{"success":"done","error":"failed","timeout":"timed_out"}
			}`, server.URL+tc.path+"?fixed=1", timeout)
			r := newRun("test", "", "request", graph{"request": {Type: "http", Metadata: json.RawMessage(meta)}})
			next, _, err := r.executeHTTP(context.Background(), "request", "Привет & мир", false, allowHTTPAttempt)
			if err != nil || next != tc.target {
				t.Fatalf("next=%q err=%v", next, err)
			}
			result := r.Data.Results["request"].(map[string]any)
			if result["status"] != tc.status {
				t.Fatalf("invalid status: %v", result)
			}
			if next == "done" && result["body"].(map[string]any)["ok"] != true {
				t.Fatalf("invalid content: %v", result)
			}
			var want any
			if tc.path == "/failure" {
				want = "provider details"
			}
			if next != "done" && (result["body"] != want || result["error"] == nil) {
				t.Fatalf("invalid error result: %v", result)
			}
		})
	}
}

func allowHTTPAttempt(context.Context) error { return nil }

func setHTTPTestClient(t *testing.T, client *http.Client) {
	t.Helper()
	previous := workflowHTTPClient
	workflowHTTPClient = client
	t.Cleanup(func() { workflowHTTPClient = previous })
}

func TestHTTPBlocksNonPublicAddresses(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1", "198.18.0.1"} {
		if isPublicHTTPAddress(netip.MustParseAddr(ip)) {
			t.Errorf("accepted non-public address %s", ip)
		}
	}
	for _, ip := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !isPublicHTTPAddress(netip.MustParseAddr(ip)) {
			t.Errorf("rejected public address %s", ip)
		}
	}
}

func TestHTTPBlockRejectsExternalFetchHeaderOverride(t *testing.T) {
	meta := `{
	  "method": "GET",
	  "url": "https://example.org/test",
	  "headers": {"X-S1-External-Fetch": "spoofed"},
	  "response": {"type": "json"},
	  "on": {"success": "done", "error": "failed"}
	}`
	r := newRun("test", "", "request", graph{"request": {Type: "http", Metadata: json.RawMessage(meta)}})
	next, _, err := r.executeHTTP(context.Background(), "request", "", false, allowHTTPAttempt)
	if err != nil || next != "failed" {
		t.Fatalf("expected error branch, got next=%q err=%v", next, err)
	}
	result := r.Data.Results["request"].(map[string]any)
	if result["error"] != "HTTP block cannot set a transport header" {
		t.Fatalf("unexpected error: %v", result["error"])
	}
}

func TestHTTPFailureLogsSafeTransportCause(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	r := newRun("fixture-run", "", "model", graph{"model": {Type: "http"}})
	err := &url.Error{URL: "https://provider.example/?key=fixture-secret", Err: &net.DNSError{Err: "no such host"}}
	outcome := httpIOError(context.Background(), err, "HTTP request failed")
	result := map[string]any{"attempts": 1, "body": "fixture-prompt"}
	if _, err := r.finishHTTP("model", map[string]string{"error": "failed"}, result, outcome.port, outcome.err); err != nil {
		t.Fatal(err)
	}
	output := logs.String()
	for _, field := range []string{`"run_id":"fixture-run"`, `"block_id":"model"`, `"transport":"dns"`, `"attempts":1`} {
		if !strings.Contains(output, field) {
			t.Fatalf("missing diagnostic %s: %s", field, output)
		}
	}
	for _, secret := range []string{"fixture-secret", "fixture-prompt", "provider.example"} {
		if strings.Contains(output, secret) {
			t.Fatal("HTTP failure exposed request data")
		}
	}
}
