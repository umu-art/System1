package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"s1_workflow_engine_api/models"
	"system1/scenario/internal/components"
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
		{"/echo", "done", 200},
		{"/failure", "failed", 400},
		{"/invalid", "failed", 200},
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
			next, err := r.executeHTTP(context.Background(), "request", "Привет & мир")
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
			if next != "done" && (result["body"] != nil || result["error"] == nil) {
				t.Fatalf("invalid error result: %v", result)
			}
		})
	}
}

func TestWeatherGraphUsesCityCoordinatesAndFormatsResponse(t *testing.T) {
	queries := make(chan string, 5)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		queries <- q.Get("latitude") + "," + q.Get("longitude")
		if req.Method != "GET" || req.URL.Path != "/v1/forecast" ||
			q.Get("current") != "temperature_2m,apparent_temperature" || req.Header.Get("Authorization") != "" {
			t.Error("unexpected weather request")
		}
		fmt.Fprint(w, `{"current":{"temperature_2m":-2.2,"apparent_temperature":-6.7}}`)
	}))
	defer server.Close()
	setHTTPTestClient(t, server.Client())

	data, err := os.ReadFile("../../../../docs/workflow/weather.graph.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct {
		Blocks []struct{ ID, Type, Metadata string }
	}
	if err := json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	source := graph{}
	for _, b := range example.Blocks {
		md := strings.Replace(b.Metadata, "https://api.open-meteo.com", server.URL, 1)
		source[b.ID] = block{Type: b.Type, Metadata: json.RawMessage(md)}
	}
	expanded, err := components.Expand(source, nil)
	if err != nil {
		t.Fatal(err)
	}

	for i, tc := range []struct{ input, city, coordinates string }{
		{"  москва  ", "Москва", "55.75,37.62"},
		{"КАЗАНЬ", "Казань", "55.79,49.12"},
		{"Великий Устюг", "Великий Устюг", "60.76,46.3"},
	} {
		r := newRun("test", "", "start", expanded)
		ctx := context.Background()
		r.advance(ctx, "")
		if r.Status != waitingMessage || r.BlockID != "wait_city" {
			t.Fatalf("expected city prompt, got %s/%s %s", r.Status, r.BlockID, r.Data.Error)
		}
		if err := r.acceptAt(ctx, "block:wait_city", models.WorkflowRunEventRequest{EventId: "unknown", Text: "Пермь"}); err != nil {
			t.Fatal(err)
		}
		if r.Status != waitingMessage || len(r.Data.Results) != 1 || len(queries) != 0 {
			t.Fatal("unknown city should return to the prompt without an HTTP request")
		}
		if err := r.acceptAt(ctx, "block:wait_city", models.WorkflowRunEventRequest{EventId: strconv.Itoa(i), Text: tc.input}); err != nil {
			t.Fatal(err)
		}
		if r.Status != completed {
			t.Fatalf("expected completed run, got %s: %s", r.Status, r.Data.Error)
		}
		select {
		case got := <-queries:
			if got != tc.coordinates {
				t.Fatalf("sent %q instead of %q", got, tc.coordinates)
			}
		case <-time.After(time.Second):
			t.Fatal("HTTP request missing")
		}
		want := tc.city + ". Сейчас -2.2 °C, ощущается как -6.7 °C."
		if len(r.Data.Messages) != 3 || r.Data.Messages[2].Text != want {
			t.Fatalf("unexpected messages: %#v", r.Data.Messages)
		}
	}
}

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
