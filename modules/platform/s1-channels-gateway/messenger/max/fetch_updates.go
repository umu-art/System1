package max

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"system1/platform/s1-channels-gateway/messenger"
)

const updatesLimit = 100

func (a *Adapter) FetchUpdates(ctx context.Context, token, cursor string, wait time.Duration) (messenger.Updates, error) {
	query := url.Values{
		"timeout": {strconv.Itoa(int(wait.Seconds()))},
		"limit":   {strconv.Itoa(updatesLimit)},
		"types":   {strings.Join(updateTypes, ",")},
	}
	if cursor != "" {
		query.Set("marker", cursor)
	}
	ctx, cancel := context.WithTimeout(ctx, wait+pollMargin)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/updates?"+query.Encode(), nil)
	if err != nil {
		return messenger.Updates{}, fmt.Errorf("max GET /updates: build request failed")
	}
	req.Header.Set("Authorization", token)
	var batch struct {
		Updates []json.RawMessage `json:"updates"`
		Marker  *int64            `json:"marker"`
	}
	if err := a.do(a.poll, req, "GET /updates", &batch); err != nil {
		return messenger.Updates{}, err
	}
	out := messenger.Updates{Payloads: make([][]byte, 0, len(batch.Updates)), Cursor: cursor}
	for _, raw := range batch.Updates {
		out.Payloads = append(out.Payloads, raw)
	}
	if batch.Marker != nil {
		out.Cursor = strconv.FormatInt(*batch.Marker, 10)
	}
	return out, nil
}
