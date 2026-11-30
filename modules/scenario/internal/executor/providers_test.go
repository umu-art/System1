package executor

import (
	"encoding/json"
	"testing"
)

func TestDialogProviderUnavailable(t *testing.T) {
	for _, kind := range []string{"create_invoice", "generate_audio", "generate_video"} {
		t.Run(kind, func(t *testing.T) {
			blocks := graph{
				"operation": {Type: kind, Metadata: json.RawMessage(`{}`)},
				"fallback":  {Type: "send_message", Metadata: json.RawMessage(`{"text":"Попробуйте позже"}`)},
			}
			start := func() *run {
				r := newRun("14fca755-e1b7-44b3-bd53-2e8ad950262c", "", "operation", blocks)
				r.Recipient.DialogID = "dialog"
				r.advance("")
				return r
			}
			r := start()
			if r.Status != failed || r.Data.Error == "" || len(r.Data.Results) != 0 {
				t.Fatalf("unavailable provider: status=%q state=%+v", r.Status, r.Data)
			}
			blocks["operation"] = block{Type: kind, Metadata: json.RawMessage(`{"onError":"fallback"}`)}
			r = start()
			if r.Status != completed || len(r.Data.Results) != 0 || len(r.Data.Messages) != 1 || r.Data.Messages[0].Text != "Попробуйте позже" {
				t.Fatalf("fallback: status=%q state=%+v", r.Status, r.Data)
			}
		})
	}
}
