package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTriggerReconcile(t *testing.T) {
	for _, status := range []int{204, 200, 401, 503, 307} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/sales/internal/reconcile" || r.Header.Get("Authorization") != "Bearer job-token" {
					t.Error("unexpected reconciliation request")
				}
				if status == 307 {
					w.Header().Set("Location", "/redirect")
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			err := trigger(context.Background(), server.URL, "job-token")
			if (err == nil) != (status == 204) {
				t.Fatalf("HTTP %d: %v", status, err)
			}
		})
	}
}
