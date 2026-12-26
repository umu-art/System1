package validator

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"s1_workflow_validator_api/models"
)

func TestCatalogExamples(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e := NewServer(nil, catalog)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest("GET", "/api/workflow-validator/workflow/block/manifest", nil))
	var manifest models.WorkflowManifestDto
	if rec.Code != 200 {
		t.Fatalf("manifest returned HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.NewDecoder(rec.Body).Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	examples := map[string][]string{
		"poll_http":       {`{"request":{"url":"https://example.org/api/jobs/{id}","path_params":{"id":{"$cel":"steps.submit.result.body.id"}},"query":{"key":{"$secret":"job_api_key"}},"headers":{"Authorization":{"$secret":"job_api_key","prefix":"Bearer "}},"response":{"type":"json"}},"success_when":"response.body.done == true","on":{"success":"done"}}`},
		"http":            {`{"method":"GET","url":"https://example.org","response":{"type":"file","kind":"video","name":"clip.mp4"}}`, `{"method":"GET","url":"https://example.org","query":{"search":{"$cel":"input.text"}},"response":{"type":"json"},"on":{"success":"done"}}`},
		"set":             {`{"assign":[{"var":"state.count","op":"increment","value":1}]}`},
		"handoff_support": {`{"onError":"fallback"}`},
		"component":       {`{"definition":{"name":"ask","version":1,"description":"Ask","entry":"reply","ports":["done"],"blocks":[{"id":"reply","type":"wait_message","metadata":{"next":"@done"}}]},"on":{}}`},
		"command":         {`{"command":"/video","scope":"entry","next":"VIDEO.greeting"}`},
		"wait_message":    {`{"priority":0,"resetAfterReceive":true,"next":"VIDEO.check"}`, `{"scope":"entry","saveAs":"request","next":"SUPPORT.reply"}`},
		"wait_payment":    {`{"paymentId":{"ref":"VIDEO.invoice.result.paymentId"},"onSucceeded":"VIDEO.credit","onCanceled":"VIDEO.payment_issue"}`},
		"send_message":    {`{"fileIds":{"ref":"ask.result.fileIds"}}`, `{"text":"Видео","fileIds":[{"ref":"download.result.body.id"},"00000000-0000-0000-0000-000000000001"]}`, `{"text":{"ref":"event.text"}}`, `{"text":"Оплатить видеопоздравление","buttons":[{"text":"Оплатить","url":{"ref":"VIDEO.invoice.result.paymentUrl"}}],"next":"VIDEO.paid"}`},
		"set_value":       {`{"ref":"input.savedAudio","value":{"ref":"VIDEO.voice.result"},"next":"VIDEO.clip"}`},
		"add_value":       {`{"ref":"state.generations_allowed","value":1,"next":"VIDEO.voice"}`},
		"condition":       {`{"cases":[{"ref":"VIDEO.greeting.result.text","transform":"length","predicate":"lt","value":30,"next":"VIDEO.ask_again"}],"default":"VIDEO.invoice"}`},
		"create_invoice":  {`{"amount":{"value":"199.00","currency":"RUB"},"description":"Видеопоздравление","next":"VIDEO.pay_link","onError":"VIDEO.payment_issue"}`},
	}
	published := make(map[string]bool, len(manifest.BlockTypes))
	for _, entry := range manifest.BlockTypes {
		published[entry.Type] = true
		t.Run(entry.Type, func(t *testing.T) {
			var schema map[string]any
			if err := json.Unmarshal([]byte(entry.Schema), &schema); err != nil {
				t.Fatal(err)
			}
			if entry.Description == "" || schema["properties"] == nil {
				t.Fatal("manifest is missing the block description or fields")
			}
			if len(examples[entry.Type]) == 0 {
				t.Fatal("missing validation case for block type")
			}
			for _, metadata := range examples[entry.Type] {
				if err := catalog.validate(models.WorkflowBlockDto{Id: "test", Type: entry.Type, Metadata: metadata}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for kind := range examples {
		if !published[kind] {
			t.Errorf("manifest is missing %q", kind)
		}
	}
}

func TestInvoicePriceLimits(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for value, valid := range map[string]bool{
		"0.01": true, "9999999999.99": true,
		"0.00": false, "001.00": false, "10.999": false, "10000000000.00": false,
	} {
		metadata := `{"amount":{"value":"` + value + `","currency":"RUB"}}`
		err := catalog.validate(models.WorkflowBlockDto{Id: "invoice", Type: "create_invoice", Metadata: metadata})
		if (err == nil) != valid {
			t.Errorf("price %q: valid=%t, err=%v", value, valid, err)
		}
	}
}

func TestHTTPRequestFileBodies(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const raw = `"body":{"type":"file","value":{"$cel":"steps.ask.result.fileIds[0]"}}`
	for _, tc := range []struct {
		method, fields string
		valid          bool
	}{
		{"POST", raw, true},
		{"POST", `"query":{"key":{"$secret":"ai_key"}},"body":{"type":"form","value":{"scope":"all","client_secret":{"$secret":"ai_key"}}}`, true},
		{"POST", `"body":{"type":"form","value":{}}`, false},
		{"POST", `"headers":{"Content-Type":"text/plain"},"body":{"type":"form","value":{"a":"b"}}`, false},
		{"POST", `"body":{"type":"form","value":{"a":[]}}`, false},
		{"POST", `"body":{"type":"json","value":[{"x":{"$secret":"invalid name"}}]}`, false},
		{"POST", `"body":{"type":"json","value":{"x":{"$secret":"key","extra":true}}}`, false},
		{"POST", `"body":{"type":"multipart","value":{"fields":{"api_key":{"$secret":"key"}},"files":{"video":{"$cel":"input.id"}}}}`, true},
		{"POST", `"body":{"type":"multipart","value":{"files":{"video":{"$secret":"file"}}}}`, false},
		{"POST", `"path_params":{"id":{"$secret":"key"}}`, false},
		{"GET", raw, false},
		{"PUT", raw + `,"headers":{"content-type":"text/plain"}`, false},
		{"POST", `"body":{"type":"file","value":"invalid"}`, false},
		{"POST", `"body":{"type":"multipart","value":{"fields":{"prompt":{"$cel":"steps.ask.result.text"}},"files":{"image[]":{"$cel":"steps.ask.result.fileIds"}}}}`, true},
		{"PATCH", `"body":{"type":"multipart","value":{"files":{"file":{"$cel":"bad."}}}}`, false},
		{"POST", `"body":{"type":"multipart","value":{"files":{}}}`, false},
		{"POST", `"body":{"type":"multipart","value":{"files":{"bad\\nname":{"$cel":"input.file"}}}}`, false},
	} {
		meta := `{"method":"` + tc.method + `","url":"https://example.org","response":{"type":"json"},` + tc.fields + `}`
		err := catalog.validate(models.WorkflowBlockDto{Id: "job", Type: "http", Metadata: meta})
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", meta, err)
		}
	}
}

func TestResponseFileRules(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		response string
		valid    bool
	}{
		{`{"type":"json","files":[{"source":"response.body.files.map(f, f.url)","kind":"photo"},{"source":"response.body.video","kind":"video","name":"video.mp4"}]}`, true},
		{`{"type":"json","files":[{"source":"response.body.audioContent","encoding":"base64","mimeType":"audio/mpeg","kind":"audio","name":"speech.mp3"}]}`, true},
		{`{"type":"json","files":[{"source":"response.body","encoding":"base64"}]}`, false},
		{`{"type":"json","files":[{"source":"response.body","encoding":"base64","mimeType":"invalid"}]}`, false},
		{`{"type":"json","files":[{"source":"response.body","encoding":"hex"}]}`, false},
		{`{"type":"json","files":[{"source":"response.body","mimeType":"audio/mpeg"}]}`, false},
		{`{"type":"text","files":[{"source":"response.body"}]}`, false},
		{`{"type":"file","files":[{"source":"response.body"}]}`, false},
		{`{"type":"json","files":[{"source":"response.body."}]}`, false},
		{`{"type":"json","files":[{"source":"response.body","kind":"other"}]}`, false},
		{`{"type":"json","files":[]}`, false},
	} {
		request := `{"method":"GET","url":"https://example.org","response":` + test.response + `}`
		for kind, meta := range map[string]string{"http": request, "poll_http": `{"request":` + request + `,"success_when":"response.body.ready"}`} {
			err := catalog.validate(models.WorkflowBlockDto{Id: "job", Type: kind, Metadata: meta})
			if (err == nil) != test.valid {
				t.Errorf("%s %s: %v", kind, meta, err)
			}
		}
	}
}

func TestRejectsInvalidMetadata(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	e.PUT("/api/workflow-validator/workflow/:workflowId/graph", (&handler{catalog: catalog}).PublishWorkflowGraph)
	for _, test := range []struct {
		metadata string
		status   int
		contains string
	}{
		{`{"text":"hi"}`, 400, "Invalid JSON request"},
		{`null`, 422, "invalid JSON"},
		{`"{"`, 422, "invalid JSON"},
		{`"{} {}"`, 422, "invalid JSON"},
		{`"{\"fileIds\":[\"bad\"]}"`, 422, "fileIds"},
		{`"{\"fileIds\":[]}"`, 422, "fileIds"},
		{`"{\"text\":100}"`, 422, "text"},
		{`"{\"unknown\":true}"`, 422, "metadata"},
	} {
		t.Run(test.metadata, func(t *testing.T) {
			body := `{"serviceId":"00000000-0000-0000-0000-000000000001","blocks":[{"id":"send","type":"send_message","metadata":` + test.metadata + `}]}`
			req := httptest.NewRequest("PUT", "/api/workflow-validator/workflow/00000000-0000-0000-0000-000000000002/graph", strings.NewReader(body))
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.contains) {
				t.Fatalf("got HTTP %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
