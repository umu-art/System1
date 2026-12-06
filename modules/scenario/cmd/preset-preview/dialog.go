//go:build presetpreview

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const previewService = "00000000-0000-0000-0000-000000000101"

// The local workbench acts as the chat channel and mock payment provider.
func registerPreviewDialog(mux *http.ServeMux, db *pgxpool.Pool, engine http.Handler) {
	mux.HandleFunc("GET /preview/runs/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		var messages json.RawMessage
		err = db.QueryRow(r.Context(), "SELECT coalesce(state->'messages','[]'::jsonb) FROM workflow.runs WHERE id=$1 AND service_id=$2", id, previewService).Scan(&messages)
		if errors.Is(err, pgx.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "Cannot read demo messages", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(messages)
	})
	mux.HandleFunc("POST /preview/runs/{id}/payments/{status}", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		status := r.PathValue("status")
		if err != nil || (status != "succeeded" && status != "canceled") {
			http.NotFound(w, r)
			return
		}
		var payment string
		err = db.QueryRow(r.Context(), `SELECT state->>'paymentId' FROM workflow.runs WHERE id=$1 AND service_id=$2 AND status='waiting_payment'`, id, previewService).Scan(&payment)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "Run is not awaiting payment", 409)
			return
		}
		if err != nil {
			http.Error(w, "Cannot read demo payment", 500)
			return
		}
		data, _ := json.Marshal(map[string]string{"eventId": uuid.NewString(), "paymentId": payment, "paymentStatus": status})
		event, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "/api/workflow-engine/run/"+id.String()+"/events", bytes.NewReader(data))
		if err != nil {
			http.Error(w, "Invalid demo event", 500)
			return
		}
		event.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(w, event)
	})
}
