package executor

import (
	"context"
	"encoding/json"
	"testing"
)

func TestDisconnectedProviders(t *testing.T) {
	t.Setenv("SALES_URL", "")
	for _, kind := range []string{"create_invoice", "generate_audio", "generate_video"} {
		t.Run(kind, func(t *testing.T) {
			blocks := graph{"operation": {Type: kind, Metadata: json.RawMessage(`{}`)}}
			first := newRun("run", "", "operation", blocks)
			first.advance(context.Background(), "")
			if first.Status != failed || first.Data.Error != "Provider is not connected" || len(first.Data.Results) != 0 {
				t.Fatalf("unexpected stub response: %+v", first.Data)
			}
			blocks["operation"] = block{Type: kind, Metadata: json.RawMessage(`{"onError":"fallback"}`)}
			blocks["fallback"] = block{Type: "send_message", Metadata: json.RawMessage(`{"text":"Попробуйте позже"}`)}
			second := newRun("run", "", "operation", blocks)
			second.Recipient.DialogID = "dialog"
			second.advance(context.Background(), "")
			if second.Status != completed || len(second.Data.Messages) != 1 || second.Data.Messages[0].Text != "Попробуйте позже" {
				t.Fatalf("onError did not run: %+v", second.Data)
			}
		})
	}
}
