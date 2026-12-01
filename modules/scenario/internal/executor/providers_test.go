package executor

import (
	"encoding/json"
	"testing"
)

func TestSimulatedProviderResults(t *testing.T) {
	for _, tc := range []struct{ kind, metadata, idField string }{
		{"create_invoice", `{"amount":{"value":"10.00","currency":"RUB"}}`, "paymentId"},
		{"generate_audio", `{"input":[{"type":"text","value":"Привет"}]}`, "assetId"},
		{"generate_video", `{"input":[{"type":"text","value":"Привет"}]}`, "assetId"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			blocks := graph{"operation": {Type: tc.kind, Metadata: json.RawMessage(tc.metadata)}}
			for _, dialog := range []string{"", "dialog"} {
				r := newRun("14fca755-e1b7-44b3-bd53-2e8ad950262c", "", "operation", blocks)
				r.Recipient.DialogID = dialog
				r.advance("")
				result, _ := r.Data.Results["operation"].(map[string]any)
				id, _ := result[tc.idField].(string)
				if r.Status != completed || result["simulated"] != true || id == "" {
					t.Fatalf("dialog=%q: status=%q result=%v error=%q", dialog, r.Status, result, r.Data.Error)
				}
			}
		})
	}
}
