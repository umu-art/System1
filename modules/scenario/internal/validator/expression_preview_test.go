package validator

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPreviewWorkflowExpressions(t *testing.T) {
	server := NewServer(nil, nil)
	body := `[
		{"expression":"dialog.balance > 0","variables":{"dialog":{}}},
		{"expression":"has(dialog.balance) && dialog.balance > 0","variables":{"dialog":{}}},
		{"expression":"has(dialog.balance) && dialog.balance > 0","variables":{"dialog":{"balance":1}}},
		{"expression":"has(dialog.preferences) && has(dialog.preferences.active) && dialog.preferences.active","variables":{"dialog":{}}},
		{"expression":"has(dialog.preferences) && has(dialog.preferences.active) && dialog.preferences.active","variables":{"dialog":{"preferences":{"active":true}}}},
		{"expression":"response.status == 404","variables":{"response":{"status":404}}}
	]`
	request := httptest.NewRequest(http.MethodPost, "/internal/workflow-validator/cel/preview", strings.NewReader(body))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("preview returned %d: %s", response.Code, response.Body)
	}
	var cases []struct {
		Result *bool  `json:"result"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 6 || cases[0].Result != nil || !strings.Contains(cases[0].Error, "no such key") {
		t.Fatalf("expected a runtime error for an unguarded read, got %s", response.Body)
	}
	for i, want := range []bool{false, true, false, true, true} {
		got := cases[i+1]
		if got.Result == nil || *got.Result != want || got.Error != "" {
			t.Errorf("case %d: want %t, got %+v", i+2, want, got)
		}
	}
}

func TestValidateWorkflowBlockExpressionsCompilesFinalBindings(t *testing.T) {
	server := NewServer(nil, nil)
	body := `[
		{"id":"invalid","type":"http","metadata":"{\"path_params\":{\"name\":{\"$cel\":\"input.key.unknownFunc()\"}}}"},
		{"id":"valid_split","type":"http","metadata":"{\"path_params\":{\"name\":{\"$cel\":\"input.key.split('/')[0]\"}}}"},
		{"id":"valid","type":"condition","metadata":"{\"cases\":[{\"expr\":\"has(dialog.active) && dialog.active\"}]}"}
	]`
	request := httptest.NewRequest(http.MethodPost, "/internal/workflow-validator/cel/validate-blocks", strings.NewReader(body))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	var issues []string
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &issues) != nil ||
		len(issues) != 1 || !strings.Contains(issues[0], "invalid: path_params") || !strings.Contains(issues[0], "unknownFunc") {
		t.Fatalf("expected a single compilation error in invalid.path_params, got %d: %s", response.Code, response.Body)
	}
}
