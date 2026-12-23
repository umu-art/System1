package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"system1/scenario/internal/testsession"
	"system1/scenario/internal/validator"
)

func TestHTTPRetriesTransientResponseAndReplaysPost(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
			body["text"] != "hello" || r.Header.Get("X-Job-Id") != "demo-run-1" {
			t.Errorf("request changed across attempts: body=%v err=%v", body, err)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer api.Close()
	setHTTPTestClient(t, api.Client())

	meta := fmt.Sprintf(`{"method":"POST","url":%q,"headers":{"X-Job-Id":"demo-run-1"},
		"body":{"type":"json","value":{"text":"hello"}},"response":{"type":"json"},
		"retry":{"max_attempts":2,"delay_ms":0,"allow_non_idempotent":true},"on":{"success":"done"}}`, api.URL)
	r := newRun("test", "", "request", graph{"request": {Type: "http", Metadata: json.RawMessage(meta)}})
	target, _, err := r.executeHTTP(context.Background(), "request", "", false, allowHTTPAttempt)
	if err != nil || target != "done" || calls.Load() != 2 || r.Data.Results["request"].(map[string]any)["attempts"] != 2 {
		t.Fatalf("target=%q calls=%d outcome=%v err=%v", target, calls.Load(), r.Data.Results, err)
	}

	var config httpParameters
	if err := json.Unmarshal([]byte(meta), &config); err != nil {
		t.Fatal(err)
	}
	config.Retry.AllowNonIdempotent = false
	result, outcome := r.requestHTTP(context.Background(), config, "", allowHTTPAttempt)
	if outcome.port != "error" || outcome.err == nil || calls.Load() != 2 || result["status"] != nil {
		t.Fatalf("POST without retry opt-in reached the provider: %v %v", result, outcome)
	}
}

func TestHTTPPollResumesFromPostgreSQL(t *testing.T) {
	testHTTPPollFromPostgreSQL(t, false)
}

func TestHTTPSubmitAndPollShareServiceLimit(t *testing.T) {
	testHTTPPollFromPostgreSQL(t, true)
}

func testHTTPPollFromPostgreSQL(t *testing.T, limited bool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	owner, service, workflowID, runID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err := db.Exec(ctx, "INSERT INTO owners.owners (id, first_name, last_name, email) VALUES ($1, 'HTTP', 'Poll', $2)", owner, owner+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, item := range []struct{ query, id string }{
			{"DELETE FROM workflow.runs WHERE id=$1", runID},
			{"DELETE FROM workflow_validator.workflows WHERE id=$1", workflowID},
			{"DELETE FROM workflow.http_limits WHERE service_id=$1", service},
			{"DELETE FROM owners.services WHERE id=$1", service},
			{"DELETE FROM owners.owners WHERE id=$1", owner},
		} {
			if _, err := db.Exec(context.Background(), item.query, item.id); err != nil {
				t.Error(err)
			}
		}
	}()
	if _, err := db.Exec(ctx, "INSERT INTO owners.services (id, owner_id, name) VALUES ($1, $2, 'HTTP poll test')", service, owner); err != nil {
		t.Fatal(err)
	}

	var submissions, checks atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/jobs":
			submissions.Add(1)
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"id":"asset/1"}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/jobs/asset%2F1":
			switch checks.Add(1) {
			case 1:
				writeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_, err := db.Exec(writeCtx, `UPDATE workflow.runs
					SET state = jsonb_set(
						jsonb_set(state, '{messages}', (state->'messages') || '[{"blockId":"check","text":"Напоминание"}]'::jsonb),
						'{events,reminder}', '{"eventId":"reminder","text":"/video"}'::jsonb)
					WHERE id=$1`, runID)
				if err != nil {
					t.Errorf("the HTTP worker blocked a concurrent run update: %v", err)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			case 2:
				fmt.Fprint(w, `{"status":"processing"}`)
			default:
				fmt.Fprint(w, `{"status":"completed","video":"ready.mp4"}`)
			}
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	setHTTPTestClient(t, upstream.Client())

	catalog, err := validator.LoadCatalog("../../../../api/src/workflow-blocks.schema.yaml")
	if err != nil {
		t.Fatal(err)
	}
	testsession.Configure(t)
	validatorServer := validator.NewServer(db, catalog)
	engine := NewServer(db, nil)
	call := func(server http.Handler, method, path, payload string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(payload))
		req.AddCookie(testsession.Cookie(t, owner))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Errorf("%s: HTTP %d: %s", path, res.Code, res.Body)
		}
		return res
	}
	type testBlock struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Metadata string `json:"metadata"`
	}
	blocks := []testBlock{
		{"start", "command", `{"scope":"entry","command":"/video","next":"submit"}`},
		{"submit", "http", fmt.Sprintf(`{"method":"POST","url":%q,"response":{"type":"json"},"on":{"success":"check"}}`, upstream.URL+"/jobs")},
		{"check", "poll_http", fmt.Sprintf(`{"request":{"url":%q,"path_params":{"id":{"$cel":"steps.submit.result.body.id"}},"response":{"type":"json"}},
			"interval_ms":250,"deadline_ms":10000,"success_when":"response.body.status == 'completed'",
			"failure_when":"response.body.status == 'failed'","on":{"success":"done","error":"stop"}}`, upstream.URL+"/jobs/{id}")},
		{"stop", "send_message", `{"text":"Опрос остановлен"}`},
		{"done", "send_message", `{"text":"Файл: {{ steps.check.result.body.video }}"}`},
	}
	payload, err := json.Marshal(map[string]any{"serviceId": service, "blocks": blocks})
	if err != nil {
		t.Fatal(err)
	}
	call(validatorServer, http.MethodPut, "/api/workflow-validator/workflow/"+workflowID+"/graph", string(payload))
	var starts sync.WaitGroup
	for i := 0; i < 2; i++ {
		starts.Go(func() {
			response := call(engine, http.MethodPost, "/api/workflow-engine/run",
				fmt.Sprintf(`{"runId":%q,"workflowId":%q,"entryBlockId":"start"}`, runID, workflowID))
			if !bytes.Contains(response.Body.Bytes(), []byte(`"status":"waiting_http"`)) {
				t.Errorf("expected persisted wait before polling: %s", response.Body)
			}
		})
	}
	starts.Wait()
	if checks.Load() != 0 || submissions.Load() != 0 {
		t.Fatalf("start ran HTTP before the worker: submissions=%d checks=%d", submissions.Load(), checks.Load())
	}

	// A new worker has only the database. Each step rehydrates the original snapshot.
	pollerDB, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pollerDB.Close()
	if limited {
		t.Setenv(httpLimitEnv, "1")
		waitForHTTPTestWindow(t, db)
	}
	if found, err := workOneHTTPRequest(ctx, pollerDB); err != nil || !found || submissions.Load() != 1 || checks.Load() != 0 {
		t.Fatalf("could not submit job once before polling: found=%v err=%v submissions=%d checks=%d", found, err, submissions.Load(), checks.Load())
	}
	if found, err := workOneHTTPRequest(ctx, pollerDB); err != nil || found {
		t.Fatalf("duplicate start submitted another job: found=%v err=%v", found, err)
	}
	if limited {
		found, err := pollOneHTTPRun(ctx, db)
		if err != nil || !found || checks.Load() != 0 || submissions.Load() != 1 {
			t.Fatalf("poll after submit: found=%v err=%v submissions=%d checks=%d", found, err, submissions.Load(), checks.Load())
		}
		var status, message, reason string
		var attempted, checked int
		err = db.QueryRow(ctx, `SELECT status, state #>> '{messages,0,text}', state #>> '{results,check,error}',
			(state #>> '{results,check,attempts}')::int, (state #>> '{results,check,checks}')::int
			FROM workflow.runs WHERE id=$1 AND next_http_poll_at IS NULL`, runID).
			Scan(&status, &message, &reason, &attempted, &checked)
		if err != nil || status != completed || message != "Опрос остановлен" || reason != errHTTPQuotaExceeded.Error() || attempted != 0 || checked != 0 {
			t.Fatalf("limited poll: %v %q %q %q attempts=%d checks=%d", err, status, message, reason, attempted, checked)
		}
		return
	}
	for check := 1; check <= 3; check++ {
		if _, err := db.Exec(ctx, "UPDATE workflow.runs SET next_http_poll_at=now() WHERE id=$1", runID); err != nil {
			t.Fatal(err)
		}
		found, err := pollOneHTTPRun(ctx, pollerDB)
		if err != nil || !found || checks.Load() != int32(check) || submissions.Load() != 1 {
			t.Fatalf("poll %d: found=%v err=%v submissions=%d checks=%d", check, found, err, submissions.Load(), checks.Load())
		}
		if check < 3 {
			var next time.Time
			err := db.QueryRow(ctx, "SELECT next_http_poll_at FROM workflow.runs WHERE id=$1 AND status='waiting_http'", runID).Scan(&next)
			if err != nil || !next.After(time.Now()) {
				t.Fatalf("check %d did not schedule another attempt: %v %v", check, next, err)
			}
		}
	}
	var reminder, message, status, event string
	var scheduled, checked int
	err = db.QueryRow(ctx, `SELECT status, state->'messages'->0->>'text', state->'messages'->1->>'text',
		state->'events'->'reminder'->>'text', (state->'results'->'check'->>'checks')::int,
		CASE WHEN next_http_poll_at IS NULL THEN 0 ELSE 1 END FROM workflow.runs WHERE id=$1`, runID).
		Scan(&status, &reminder, &message, &event, &checked, &scheduled)
	if err != nil || status != completed || reminder != "Напоминание" || message != "Файл: ready.mp4" || event != "/video" || checked != 3 || scheduled != 0 {
		t.Fatalf("unexpected result: %s %q %q event=%q checks=%d scheduled=%d err=%v", status, reminder, message, event, checked, scheduled, err)
	}
}

func TestExpiredHTTPPollTakesTimeoutPortWithoutChecking(t *testing.T) {
	ctx := context.Background()
	g := graph{
		"check": {Type: "poll_http", Metadata: json.RawMessage(`{"request":{"url":"https://example.org","response":{"type":"json"}},"success_when":"true","on":{"timeout":"end"}}`)},
		"end":   {Type: "send_message", Metadata: json.RawMessage(`{"text":"Время вышло"}`)},
	}
	r := newRun("test", "", "check", g)
	if err := r.beginHTTPPoll("check", ""); err != nil {
		t.Fatal(err)
	}
	r.Data.HTTPPoll.Deadline = time.Now().Add(-time.Second)
	if err := r.resumeHTTPPoll(ctx, allowHTTPAttempt); err != nil {
		t.Fatal(err)
	}
	result := r.Data.Results["check"].(map[string]any)
	if r.Status != completed || r.NextHTTPPollAt != nil || result["checks"] != 0 || r.Data.Messages[0].Text != "Время вышло" {
		t.Fatalf("unexpected timeout outcome: %+v", r)
	}
}
