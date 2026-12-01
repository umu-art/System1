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
	e.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/workflow/block/manifest", nil))
	var manifest models.WorkflowManifestDto
	if rec.Code != 200 {
		t.Fatalf("manifest returned HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.NewDecoder(rec.Body).Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.BlockTypes) != 10 {
		t.Fatalf("got %d block types", len(manifest.BlockTypes))
	}
	for _, entry := range manifest.BlockTypes {
		t.Run(entry.Type, func(t *testing.T) {
			var schema map[string]any
			if err := json.Unmarshal([]byte(entry.Schema), &schema); err != nil {
				t.Fatal(err)
			}
			if entry.Description == "" || schema["properties"] == nil {
				t.Fatal("manifest is missing the block description or fields")
			}
			examples, ok := schema["examples"].([]any)
			if !ok || len(examples) == 0 {
				t.Fatal("manifest is missing block examples")
			}
			for _, sample := range examples {
				object, ok := sample.(map[string]any)
				if !ok {
					t.Fatalf("expected metadata object, got %T", sample)
				}
				encoded, err := json.Marshal(object)
				if err != nil {
					t.Fatal(err)
				}
				if err := catalog.validate(models.WorkflowBlockDto{Id: "test", Type: entry.Type, Metadata: string(encoded)}); err != nil {
					t.Fatal(err)
				}
			}
		})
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
			req := httptest.NewRequest("PUT", "/v1/workflow/00000000-0000-0000-0000-000000000002/graph", strings.NewReader(body))
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.contains) {
				t.Fatalf("got HTTP %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
