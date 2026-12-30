package executor

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"system1/scenario/internal/validator"
)

func ownerCookies(t *testing.T) func(string) *http.Cookie {
	t.Helper()
	publicKey, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_PUBLIC_KEY", base64.StdEncoding.EncodeToString(publicKey))
	t.Setenv("AUTH_COOKIE_NAME", "s1_token")
	return func(ownerID string) *http.Cookie {
		t.Helper()
		claims := jwt.MapClaims{"sub": ownerID, "exp": time.Now().Add(time.Hour).Unix()}
		value, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: "s1_token", Value: value}
	}
}

func TestWorkflowHTTPCredentialFromStorageToProvider(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated TEST_DATABASE_URL")
	}
	t.Setenv(httpCredentialEncryptionKey, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)))
	cookieFor := ownerCookies(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	owner, service, otherOwner, otherService, workflowID, runID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, pair := range [][2]string{{owner, service}, {otherOwner, otherService}} {
		if _, err := db.Exec(ctx, "INSERT INTO owners.owners (id, first_name, last_name, email) VALUES ($1,'HTTP','Test',$2)", pair[0], pair[0]+"@example.invalid"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, "INSERT INTO owners.services (id, owner_id, name) VALUES ($1,$2,'HTTP credential fixture')", pair[1], pair[0]); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		for _, stmt := range []struct{ sql, arg string }{
			{"DELETE FROM workflow.runs WHERE id=$1", runID},
			{"DELETE FROM workflow_validator.workflows WHERE id=$1", workflowID},
			{"DELETE FROM workflow.http_credentials WHERE service_id=$1", service},
			{"DELETE FROM workflow.http_limits WHERE service_id=$1", service},
			{"DELETE FROM owners.owners WHERE id=$1", owner},
			{"DELETE FROM owners.owners WHERE id=$1", otherOwner},
		} {
			if _, err := db.Exec(context.Background(), stmt.sql, stmt.arg); err != nil {
				t.Error(err)
			}
		}
	}()

	const secret = "provider-private-fixture-value+&="
	authorization := make(chan string, 4)
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/form" {
			if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.ParseForm() != nil ||
				r.PostForm.Get("client_secret") != secret || r.PostForm.Get("title") != "Привет & мир" || r.PostForm.Get("count") != "42" || r.PostForm.Get("flag") != "true" {
				t.Error("invalid encoded form")
			}
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "invalid", "nested": []any{secret, url.QueryEscape(secret)}, "access_token": "sensitive"})
			return
		}
		authorization <- r.Header.Get("Authorization")
		var data struct{ Keys []string }
		if r.URL.Query().Get("key") != secret || json.NewDecoder(r.Body).Decode(&data) != nil || len(data.Keys) != 1 || data.Keys[0] != "prefix "+secret {
			t.Error("missing query or nested JSON credential")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "echo": r.URL.String(), secret: secret})
	}))
	defer provider.Close()
	setHTTPTestClient(t, provider.Client())
	engine := NewServer(db, nil)
	catalog, err := validator.LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	workflows := validator.NewServer(db, catalog)
	call := func(handler http.Handler, method, path, ownerID string, body any, status int) string {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if ownerID != "" {
			req.AddCookie(cookieFor(ownerID))
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != status || strings.Contains(response.Body.String(), secret) {
			t.Fatalf("%s %s: got status %d, want %d, secret exposed: %t", method, path, response.Code, status, strings.Contains(response.Body.String(), secret))
		}
		return response.Body.String()
	}

	credentialPath := "/api/workflow-engine/services/" + service + "/http-credentials"
	settings := map[string]any{"origin": provider.URL, "values": map[string]string{"speech_key": secret}}
	call(engine, "PUT", credentialPath, "", settings, 401)
	call(engine, "PUT", credentialPath, otherOwner, settings, 404)
	call(engine, "PUT", credentialPath, owner, settings, 204)
	listed := call(engine, "GET", credentialPath, owner, nil, 200)
	if !strings.Contains(listed, `"name":"speech_key"`) || !strings.Contains(listed, provider.URL) {
		t.Fatal("credential reference is missing")
	}
	var encrypted []byte
	if err := db.QueryRow(ctx, "SELECT secret FROM workflow.http_credentials WHERE service_id=$1", service).Scan(&encrypted); err != nil || len(encrypted) <= len(secret) || bytes.Contains(encrypted, []byte(secret)) {
		t.Fatalf("credential was not stored as ciphertext: %v", err)
	}

	raw, err := json.Marshal(map[string]any{
		"method": "POST", "url": provider.URL + "/speech", "response": map[string]string{"type": "json"},
		"query":   map[string]any{"key": map[string]string{"$secret": "speech_key"}},
		"body":    map[string]any{"type": "json", "value": map[string]any{"keys": []any{map[string]string{"$secret": "speech_key", "prefix": "prefix "}}}},
		"headers": map[string]any{"Authorization": map[string]string{"$secret": "speech_key", "prefix": "Bearer "}},
	})
	if err != nil {
		t.Fatal(err)
	}
	graphPath := "/api/workflow-validator/workflow/" + workflowID + "/graph?userId=" + owner
	payload := map[string]any{"serviceId": service, "blocks": []map[string]string{
		{"id": "start", "type": "command", "metadata": `{"command":"/speech","scope":"entry","next":"wait"}`},
		{"id": "wait", "type": "wait_message", "metadata": `{"next":"call"}`},
		{"id": "call", "type": "http", "metadata": string(raw)},
	}}
	call(workflows, "PUT", graphPath, "", payload, 401)
	call(workflows, "PUT", graphPath, owner, payload, 200)
	start := map[string]string{"runId": runID, "workflowId": workflowID, "entryBlockId": "start"}
	call(engine, "POST", "/api/workflow-engine/run?userId="+owner, "", start, 401)
	call(engine, "POST", "/api/workflow-engine/run?userId="+owner, owner, start, 200)
	eventPath := "/api/workflow-engine/run/" + runID + "/events?userId=" + owner
	event := map[string]string{"eventId": uuid.NewString(), "text": "hello"}
	call(engine, "POST", eventPath, otherOwner, event, 404)
	accepted := call(engine, "POST", eventPath, owner, event, 200)
	if !strings.Contains(accepted, `"status":"waiting_http"`) || len(authorization) != 0 {
		t.Fatalf("expected a queued HTTP step before contacting the provider: %s", accepted)
	}
	if found, err := workOneHTTPRequest(ctx, db); err != nil || !found {
		t.Fatalf("HTTP worker did not handle the queued step: found=%v err=%v", found, err)
	}
	select {
	case header := <-authorization:
		if header != "Bearer "+secret {
			t.Fatal("provider did not receive the configured authorization header")
		}
	default:
		t.Fatal("provider did not receive the HTTP request")
	}
	var state string
	if err := db.QueryRow(ctx, "SELECT state::text FROM workflow.runs WHERE id=$1", runID).Scan(&state); err != nil || !strings.Contains(state, "[REDACTED]") || strings.Contains(state, secret) || strings.Contains(state, url.QueryEscape(secret)) {
		t.Fatalf("echoed credential was not masked in persisted state: %v", err)
	}
	var params httpParameters
	if err := json.Unmarshal([]byte(`{"method":"POST","body":{"type":"form","value":{"client_secret":{"$secret":"speech_key"},"title":{"$cel":"event.text"},"count":42,"flag":true}}}`), &params); err != nil {
		t.Fatal(err)
	}
	params.URL = provider.URL + "/form"
	run := newRun("test", "", "call", graph{})
	run.ServiceID = service
	result, outcome := run.requestHTTP(withCredentialDB(ctx, db), params, "Привет & мир", serviceHTTPBudget(db, service))
	body, _ := result["body"].(map[string]any)
	data, _ := json.Marshal(result)
	if outcome.port != "error" || result["status"] != float64(422) || body["code"] != "invalid" || body["access_token"] != "[REDACTED]" || bytes.Count(data, []byte("[REDACTED]")) != 3 {
		t.Error("missing error details or unsafe response")
	}
	for _, scope := range [][2]string{{otherService, provider.URL}, {service, "https://different.example.org"}} {
		_, err := resolveHTTPCredential(withCredentialDB(ctx, db), scope[0], scope[1], "speech_key")
		if err == nil {
			t.Fatal("credential escaped its service or origin")
		}
	}
}
