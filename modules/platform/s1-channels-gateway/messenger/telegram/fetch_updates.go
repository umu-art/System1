package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

func (a *Adapter) FetchUpdates(ctx context.Context, token, cursor string, wait time.Duration) (messenger.Updates, error) {
	params := map[string]any{
		"timeout":         int(wait.Seconds()),
		"allowed_updates": allowedUpdates,
	}
	if cursor != "" {
		offset, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return messenger.Updates{}, fmt.Errorf("telegram getUpdates: invalid cursor %q", cursor)
		}
		params["offset"] = offset
	}
	body, err := json.Marshal(params)
	if err != nil {
		return messenger.Updates{}, fmt.Errorf("telegram getUpdates: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, wait+pollMargin)
	defer cancel()
	var batch []json.RawMessage
	if err := a.post(ctx, a.poll, token, "getUpdates", "application/json", bytes.NewReader(body), &batch); err != nil {
		return messenger.Updates{}, err
	}
	return splitUpdates(batch, cursor), nil
}

func splitUpdates(batch []json.RawMessage, cursor string) messenger.Updates {
	out := messenger.Updates{Payloads: make([][]byte, 0, len(batch)), Cursor: cursor}
	var next int64
	for _, raw := range batch {
		out.Payloads = append(out.Payloads, raw)
		var u struct {
			UpdateID *int64 `json:"update_id"`
		}
		if json.Unmarshal(raw, &u) == nil && u.UpdateID != nil && *u.UpdateID+1 > next {
			next = *u.UpdateID + 1
		}
	}
	if next > 0 {
		out.Cursor = strconv.FormatInt(next, 10)
	}
	return out
}
