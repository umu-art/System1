package executor

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"system1/scenario/internal/expressions"
)

func TestHTTPErrorBodyBounds(t *testing.T) {
	for _, tc := range []struct {
		status      int
		media, data string
		want        any
	}{
		{302, "text/plain", "redirect", nil},
		{503, "text/plain", "try later", "try later"},
		{503, "text/plain", strings.Repeat("x", maxHTTPErrorBody+1), nil},
		{400, "application/json", `{"invalid":"\u0000"}`, nil},
		{400, "application/json", "{broken", nil},
		{400, "text/plain", "\xff", nil},
		{400, "application/octet-stream", "binary", nil},
		{404, "text/html", "<html>", nil},
	} {
		res := &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {tc.media}}, ContentLength: -1, Body: io.NopCloser(strings.NewReader(tc.data))}
		if got := httpErrorBody(res, nil); got != tc.want {
			t.Errorf("%d %s: unexpected error body", tc.status, tc.media)
		}
	}
}

func TestHTTPBindingsDoNotResolveUserData(t *testing.T) {
	value, err := expressions.BindHTTP(map[string]any{"$cel": "event.text"}, func(string) (any, error) {
		return map[string]any{"$secret": "key"}, nil
	}, func(string) (string, error) { t.Fatal("user input was resolved as a credential"); return "", nil })
	if err != nil || value.(map[string]any)["$secret"] != "key" {
		t.Fatal("unexpected CEL result")
	}
}
