package validator

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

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
		"poll_http":       {`{"request":{"url":"https://example.org/api/jobs/{id}","path_params":{"id":{"$cel":"steps.submit.result.body.id"}},"response":{"type":"json"}},"success_when":"response.body.done == true","on":{"success":"done"}}`},
		"http":            {`{"method":"GET","url":"https://example.org","query":{"search":{"$cel":"input.text"}},"response":{"type":"json"},"on":{"success":"done"}}`},
		"set":             {`{"assign":[{"var":"state.count","op":"increment","value":1}]}`},
		"handoff_support": {`{"onError":"fallback"}`},
		"component":       {`{"definition":{"name":"ask","version":1,"description":"Ask","entry":"reply","ports":["done"],"blocks":[{"id":"reply","type":"wait_message","metadata":{"next":"@done"}}]},"on":{}}`},
		"command":         {`{"command":"/video","scope":"entry","next":"VIDEO.greeting"}`},
		"wait_message":    {`{"priority":0,"resetAfterReceive":true,"next":"VIDEO.check"}`, `{"scope":"entry","saveAs":"request","next":"SUPPORT.reply"}`},
		"wait_payment":    {`{"paymentId":{"ref":"VIDEO.invoice.result.paymentId"},"onSucceeded":"VIDEO.credit","onCanceled":"VIDEO.payment_issue"}`},
		"send_message":    {`{"text":{"ref":"event.text"}}`, `{"text":"Оплатить видеопоздравление","buttons":[{"text":"Оплатить","url":{"ref":"VIDEO.invoice.result.paymentUrl"}}],"next":"VIDEO.paid"}`},
		"set_value":       {`{"ref":"input.savedAudio","value":{"ref":"VIDEO.voice.result"},"next":"VIDEO.clip"}`},
		"add_value":       {`{"ref":"state.generations_allowed","value":1,"next":"VIDEO.voice"}`},
		"condition":       {`{"cases":[{"ref":"VIDEO.greeting.result.text","transform":"length","predicate":"lt","value":30,"next":"VIDEO.ask_again"}],"default":"VIDEO.invoice"}`},
		"create_invoice":  {`{"shopId":"shop-example","secretKey":"<секретный ключ>","amount":{"value":"199.00","currency":"RUB"},"returnUrl":"https://example.org/return","description":"Видеопоздравление","next":"VIDEO.pay_link","onError":"VIDEO.payment_issue"}`},
		"generate_audio":  {`{"model":"tts-example","input":[{"type":"text","value":"Дорогие друзья!"},{"type":"text","value":{"ref":"VIDEO.greeting.result.text"}}],"next":"VIDEO.clip","onError":"VIDEO.generation_issue"}`},
		"generate_video":  {`{"model":"video-example","input":[{"type":"img","value":{"ref":"input.firstFrame"}},{"type":"img","value":{"ref":"input.lastFrame"}},{"type":"audio","value":{"ref":"VIDEO.voice.result"}},{"type":"text","value":"Сделай переход от первого кадра ко второму под озвучку."}],"next":"VIDEO.deliver","onError":"VIDEO.generation_issue"}`},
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

func TestRejectsInvalidMetadata(t *testing.T) {
	catalog, err := LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e := NewServer(nil, catalog)
	for _, test := range []struct {
		metadata string
		status   int
		contains string
	}{
		{`{"text":"hi"}`, 400, "Invalid JSON request"},
		{`null`, 422, "invalid JSON"},
		{`"{"`, 422, "invalid JSON"},
		{`"{} {}"`, 422, "invalid JSON"},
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
