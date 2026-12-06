//go:build presetpreview

package executor

import "encoding/json"

// In-process receipts for the local workbench. No payment or media request leaves the machine.
func (r *run) provider(id, kind string, p parameters) (string, error) {
	switch kind {
	case "create_invoice":
		var spec struct{ Amount any }
		if err := json.Unmarshal(r.Graph[id].Metadata, &spec); err != nil {
			return "", err
		}
		r.Data.Results[id] = map[string]any{"paymentId": r.ID + "/" + id, "paymentUrl": "https://example.invalid/preview", "amount": spec.Amount}
	default:
		media := "audio"
		mime := "audio/mpeg"
		if kind == "generate_video" {
			media = "video"
			mime = "video/mp4"
		}
		r.Data.Results[id] = map[string]any{"assetId": "preview:" + r.ID + "/" + id, "kind": media, "mimeType": mime}
	}
	return p.Next, nil
}
