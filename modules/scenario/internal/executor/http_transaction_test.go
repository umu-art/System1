package executor

import (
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

	dialogsapi "s1_dialogs_api/models"
)

func TestHTTPCommitsProgressBeforeRequest(t *testing.T) {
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
	t.Cleanup(db.Close)
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}

	owner, service, workflowID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	dialogID, clientID := uuid.NewString(), uuid.NewString()
	messageID, parallelID, expiredID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	eventID, parallelEventID, expiredEventID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		for _, cleanup := range []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM workflow.inbound_messages WHERE id IN ($1, $2, $3)", []any{messageID, parallelID, expiredID}},
			{"DELETE FROM workflow.runs WHERE workflow_id=$1", []any{workflowID}},
			{"DELETE FROM workflow_validator.workflows WHERE id=$1", []any{workflowID}},
			{"DELETE FROM workflow.dialog_variables WHERE service_id=$1 AND dialog_id=$2", []any{service, dialogID}},
			{"DELETE FROM dialogs.dialogs WHERE id=$1", []any{dialogID}},
			{"DELETE FROM workflow.http_limits WHERE service_id=$1", []any{service}},
			{"DELETE FROM owners.services WHERE id=$1", []any{service}},
			{"DELETE FROM owners.owners WHERE id=$1", []any{owner}},
		} {
			if _, err := db.Exec(context.Background(), cleanup.sql, cleanup.args...); err != nil {
				t.Error(err)
			}
		}
	})

	started, release := make(chan struct{}), make(chan struct{})
	var requests, followups atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodPost && req.URL.Query().Get("prompt") == "video" && req.URL.Query().Get("generating") == "true":
			if requests.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
				w.WriteHeader(http.StatusNotFound)
			case <-req.Context().Done():
			}
		case req.Method == http.MethodPost && req.URL.Query().Get("prompt") == "parallel" && req.URL.Query().Get("generating") == "true":
			requests.Add(1)
			w.WriteHeader(http.StatusNotFound)
		case req.Method == http.MethodGet && req.URL.Path == "/follow" && req.URL.Query().Get("status") == "404":
			followups.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected HTTP request: %s %s", req.Method, req.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	setHTTPTestClient(t, upstream.Client())

	snapshot := graph{
		"start": {Type: "wait_message", Metadata: json.RawMessage(`{"scope":"entry","next":"choose"}`)},
		"choose": {Type: "condition", Metadata: json.RawMessage(`{"cases":[
			{"expr":"event.text == 'parallel'","next":"readShared"}],"default":"prepare"}`)},
		"readShared": {Type: "condition", Metadata: json.RawMessage(`{"cases":[
			{"predicate":"eq","ref":"dialog.generating","value":true,"next":"progress"}],"default":"unknown"}`)},
		"prepare":  {Type: "set_value", Metadata: json.RawMessage(`{"ref":"dialog.generating","value":true,"next":"progress"}`)},
		"progress": {Type: "send_message", Metadata: json.RawMessage(`{"text":"Видео генерируется","next":"http"}`)},
		"http": {Type: "http", Metadata: json.RawMessage(fmt.Sprintf(`{"method":"POST","url":%q,
			"query":{"prompt":{"$cel":"event.text"},"generating":{"$cel":"dialog.generating"}},"on":{"error":"check"}}`, upstream.URL))},
		"check": {Type: "condition", Metadata: json.RawMessage(`{"cases":[
			{"predicate":"eq","ref":"http.result.status","value":404,"next":"follow"}],"default":"unknown"}`)},
		"follow": {Type: "http", Metadata: json.RawMessage(fmt.Sprintf(`{"method":"GET","url":%q,
			"query":{"status":{"$cel":"steps.http.result.status"}},"on":{"success":"finishMode"}}`, upstream.URL+"/follow"))},
		"finishMode": {Type: "condition", Metadata: json.RawMessage(`{"cases":[
			{"expr":"event.text == 'parallel'","next":"parallelFinish"}],"default":"finish"}`)},
		"parallelFinish": {Type: "set_value", Metadata: json.RawMessage(`{"ref":"dialog.parallel_finished","value":true,"next":"reply"}`)},
		"finish":         {Type: "set_value", Metadata: json.RawMessage(`{"ref":"dialog.generating","value":false,"next":"reply"}`)},
		"reply":          {Type: "send_message", Metadata: json.RawMessage(`{"text":"Видео не найдено"}`)},
		"unknown":        {Type: "send_message", Metadata: json.RawMessage(`{"text":"Результат запроса неизвестен"}`)},
	}
	exec("INSERT INTO owners.owners (id, first_name, last_name, email) VALUES ($1, 'HTTP', 'Test', $2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services (id, owner_id, name) VALUES ($1, $2, 'HTTP transaction test')", service, owner)
	exec("INSERT INTO dialogs.dialogs (id, service_id, type) VALUES ($1, $2, 'private')", dialogID, service)
	exec("INSERT INTO workflow_validator.workflows (id, service_id, compiled_graph) VALUES ($1, $2, $3)", workflowID, service, snapshot)
	exec("INSERT INTO workflow_validator.blocks (workflow_id, id, type, metadata) VALUES ($1, 'start', 'wait_message', $2)", workflowID, snapshot["start"].Metadata)

	dialogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/dialogs/client":
			w.WriteHeader(http.StatusOK)
		case "/api/dialogs/dialog":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(dialogsapi.DialogDto{
				Id: dialogID, ServiceId: service, ClientIds: []string{clientID},
				Type: dialogsapi.DIALOGTYPE_PRIVATE, Status: dialogsapi.DIALOGSTATUS_ACTIVE,
			})
		case "/api/dialogs/message":
			var reply dialogsapi.CreateMessageRequest
			if err := json.NewDecoder(req.Body).Decode(&reply); err != nil || reply.Text != "Видео генерируется" {
				t.Errorf("unexpected progress reply: %v, %v", reply, err)
			}
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected dialogs request: %s", req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dialogs.Close()
	m := &Messaging{db: db, dialogs: dialogsClient{baseURL: dialogs.URL, http: dialogs.Client()}}
	message := dialogsapi.MessageDto{Id: messageID, ClientId: clientID, DialogId: dialogID, Text: "video"}
	if err := m.applyMessage(ctx, message, service, eventID); err != nil {
		t.Fatal(err)
	}
	var runID string
	if err := db.QueryRow(ctx, "SELECT run_id::text FROM workflow.inbound_messages WHERE id=$1", messageID).Scan(&runID); err != nil {
		t.Fatal(err)
	}

	// Register the follow-up with an earlier ready_at to verify that readiness cannot invert sequence.
	exec(`INSERT INTO workflow.http_requests
		(run_id, sequence_number, block_id, ready_at, event_text, segment_steps)
		SELECT run_id, sequence_number + 2, 'follow', now() - interval '1 minute', '', 0
		FROM workflow.http_requests WHERE run_id=$1`, runID)

	unblock := sync.OnceFunc(func() { close(release) })
	workerDone := make(chan struct{})
	var worked bool
	var workErr error
	go func() {
		worked, workErr = workOneHTTPRequest(ctx, db)
		close(workerDone)
	}()
	defer func() {
		unblock()
		<-workerDone
	}()
	select {
	case <-started:
	case <-workerDone:
		t.Fatalf("worker stopped before calling provider: %v", workErr)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	var status, savedEvent, generating, replyStatus, replyText string
	err = db.QueryRow(ctx, `SELECT r.status, r.state->'events'->$2::text->>'text', d.variables->>'generating'
		FROM workflow.runs r JOIN workflow.dialog_variables d ON d.service_id=r.service_id AND d.dialog_id=r.dialog_id
		WHERE r.id=$1`, runID, eventID).Scan(&status, &savedEvent, &generating)
	if err != nil || status != waitingHTTP || savedEvent != "video" || generating != "true" {
		t.Fatalf("progress is not visible during HTTP: status=%q event=%q generating=%q err=%v", status, savedEvent, generating, err)
	}
	if err := m.applyMessage(ctx, message, service, eventID); err != nil {
		t.Fatal(err)
	}
	if found, err := workOneHTTPRequest(ctx, db); err != nil || found {
		t.Fatalf("second worker took the same request: found=%v err=%v", found, err)
	}
	if sent, err := m.sendReply(ctx); err != nil || !sent {
		t.Fatalf("could not send committed message during HTTP: sent=%v err=%v", sent, err)
	}

	// The first run remains blocked on the provider while another run finishes both HTTP steps.
	parallel := message
	parallel.Id, parallel.Text = parallelID, "parallel"
	if err := m.applyMessage(ctx, parallel, service, parallelEventID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if found, err := workOneHTTPRequest(ctx, db); err != nil || !found {
			t.Fatalf("parallel run could not advance: found=%v err=%v", found, err)
		}
	}
	var parallelStatus string
	err = db.QueryRow(ctx, `SELECT r.status FROM workflow.inbound_messages i
		JOIN workflow.runs r ON r.id=i.run_id WHERE i.id=$1`, parallelID).Scan(&parallelStatus)
	if err != nil || parallelStatus != completed || followups.Load() != 1 {
		t.Fatalf("parallel run did not finish independently: status=%q followups=%d err=%v", parallelStatus, followups.Load(), err)
	}

	unblock()
	<-workerDone
	if !worked || workErr != nil || requests.Load() != 2 || followups.Load() != 1 {
		t.Fatalf("worker did not finish first step once: worked=%v requests=%d followups=%d err=%v", worked, requests.Load(), followups.Load(), workErr)
	}
	if found, err := workOneHTTPRequest(ctx, db); err != nil || !found || followups.Load() != 2 {
		t.Fatalf("first run did not perform its next HTTP step in order: found=%v followups=%d err=%v", found, followups.Load(), err)
	}
	var parallelFinished bool
	err = db.QueryRow(ctx, `SELECT r.status, d.variables->>'generating', (d.variables->>'parallel_finished')::boolean,
		r.state #>> '{messages,0,dialogsStatus}', r.state #>> '{messages,1,text}'
		FROM workflow.runs r JOIN workflow.dialog_variables d ON d.service_id=r.service_id AND d.dialog_id=r.dialog_id
		WHERE r.id=$1`, runID).Scan(&status, &generating, &parallelFinished, &replyStatus, &replyText)
	if err != nil || status != completed || generating != "false" || !parallelFinished || replyStatus != "accepted" || replyText != "Видео не найдено" {
		t.Fatalf("unexpected continuation: status=%q generating=%q parallel=%v reply=%q %q err=%v", status, generating, parallelFinished, replyStatus, replyText, err)
	}

	var historyCount int
	var finishedInOrder bool
	err = db.QueryRow(ctx, `SELECT count(*),
		coalesce(bool_and(completed_at IS NOT NULL AND started_at IS NOT NULL AND event_text IS NULL AND attempts = 1), false)
		AND count(*) FILTER (WHERE block_id='http' AND outcome='error' AND http_status=404) = 1
		AND count(*) FILTER (WHERE block_id='follow' AND outcome='success' AND http_status=200) = 1
		AND max(sequence_number) FILTER (WHERE block_id='http') < min(sequence_number) FILTER (WHERE block_id='follow')
		AND max(completed_at) FILTER (WHERE block_id='http') <= min(started_at) FILTER (WHERE block_id='follow')
		FROM workflow.http_requests WHERE run_id=$1`, runID).Scan(&historyCount, &finishedInOrder)
	if err != nil || historyCount != 2 || !finishedInOrder {
		t.Fatalf("history did not retain both requests in order: count=%d in_order=%v err=%v", historyCount, finishedInOrder, err)
	}

	// Simulate lease expiry after a worker reserved a POST and lost its result.
	message.Id, message.Text = expiredID, "expired"
	if err := m.applyMessage(ctx, message, service, expiredEventID); err != nil {
		t.Fatal(err)
	}
	claimed, request, err := claimHTTPRequest(ctx, db)
	if err != nil || claimed == nil || request.AlreadyStarted {
		t.Fatalf("could not reserve new request: claimed=%v request=%+v err=%v", claimed != nil, request, err)
	}
	exec("UPDATE workflow.http_requests SET ready_at=now() WHERE run_id=$1 AND sequence_number=$2", claimed.ID, request.SequenceNumber)
	if found, err := workOneHTTPRequest(ctx, db); err != nil || !found || requests.Load() != 2 {
		t.Fatalf("could not recover expired lease without resending: found=%v requests=%d err=%v", found, requests.Load(), err)
	}
	err = db.QueryRow(ctx, `SELECT status, state #>> '{messages,1,text}' FROM workflow.runs WHERE id=$1`, claimed.ID).Scan(&status, &replyText)
	if err != nil || status != completed || replyText != "Результат запроса неизвестен" {
		t.Fatalf("expired lease took the wrong branch: status=%q reply=%q err=%v", status, replyText, err)
	}
	var outcome, requestError string
	var attempts int
	err = db.QueryRow(ctx, `SELECT outcome, error_message, attempts FROM workflow.http_requests
		WHERE run_id=$1 AND sequence_number=$2 AND completed_at IS NOT NULL`, claimed.ID, request.SequenceNumber).
		Scan(&outcome, &requestError, &attempts)
	if err != nil || outcome != "error" || requestError != "HTTP attempt was interrupted before its result was saved" || attempts != 0 {
		t.Fatalf("missing expired request history: outcome=%q error=%q attempts=%d err=%v", outcome, requestError, attempts, err)
	}
}
