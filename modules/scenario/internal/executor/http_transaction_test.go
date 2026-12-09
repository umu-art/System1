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
	messageID, secondID := uuid.NewString(), uuid.NewString()
	eventID, secondEventID := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		for _, cleanup := range []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM workflow.inbound_messages WHERE id IN ($1, $2)", []any{messageID, secondID}},
			{"DELETE FROM workflow.runs WHERE workflow_id=$1", []any{workflowID}},
			{"DELETE FROM workflow_validator.workflows WHERE id=$1", []any{workflowID}},
			{"DELETE FROM owners.services WHERE id=$1", []any{service}},
			{"DELETE FROM owners.owners WHERE id=$1", []any{owner}},
		} {
			if _, err := db.Exec(context.Background(), cleanup.sql, cleanup.args...); err != nil {
				t.Error(err)
			}
		}
	})

	started, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Query().Get("prompt") != "video" {
			t.Errorf("unexpected HTTP request: %s %s", req.Method, req.URL)
		}
		if requests.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			w.WriteHeader(http.StatusNotFound)
		case <-req.Context().Done():
		}
	}))
	defer upstream.Close()
	setHTTPTestClient(t, upstream.Client())

	snapshot := graph{
		"start":    {Type: "wait_message", Metadata: json.RawMessage(`{"scope":"entry","next":"prepare"}`)},
		"prepare":  {Type: "set_value", Metadata: json.RawMessage(`{"ref":"state.dialog.generating","value":true,"next":"progress"}`)},
		"progress": {Type: "send_message", Metadata: json.RawMessage(`{"text":"Видео генерируется","next":"http"}`)},
		"http": {Type: "http", Metadata: json.RawMessage(fmt.Sprintf(`{"method":"POST","url":%q,
			"query":{"prompt":{"$cel":"event.text"}},"on":{"error":"check"}}`, upstream.URL))},
		"check": {Type: "condition", Metadata: json.RawMessage(`{"cases":[
			{"predicate":"eq","ref":"http.result.status","value":404,"next":"finish"}],"default":"unknown"}`)},
		"finish":  {Type: "set_value", Metadata: json.RawMessage(`{"ref":"state.dialog.generating","value":false,"next":"reply"}`)},
		"reply":   {Type: "send_message", Metadata: json.RawMessage(`{"text":"Видео не найдено"}`)},
		"unknown": {Type: "send_message", Metadata: json.RawMessage(`{"text":"Результат запроса неизвестен"}`)},
	}
	exec("INSERT INTO owners.owners (id, first_name, last_name, email) VALUES ($1, 'HTTP', 'Test', $2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services (id, owner_id, name) VALUES ($1, $2, 'HTTP transaction test')", service, owner)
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

	unblock := sync.OnceFunc(func() { close(release) })
	workerDone := make(chan struct{})
	var worked bool
	var workErr error
	go func() {
		worked, workErr = pollOneHTTPRun(ctx, db)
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
	err = db.QueryRow(ctx, `SELECT status, state->'events'->$2::text->>'text',
		variables #>> '{state,dialog,generating}'
		FROM workflow.runs WHERE id=$1`, runID, eventID).Scan(&status, &savedEvent, &generating)
	if err != nil || status != waitingHTTP || savedEvent != "video" || generating != "true" {
		t.Fatalf("progress is not visible during HTTP: status=%q event=%q generating=%q err=%v", status, savedEvent, generating, err)
	}
	if err := m.applyMessage(ctx, message, service, eventID); err != nil {
		t.Fatal(err)
	}
	if found, err := pollOneHTTPRun(ctx, db); err != nil || found {
		t.Fatalf("second worker took the same request: found=%v err=%v", found, err)
	}
	if sent, err := m.sendReply(ctx); err != nil || !sent {
		t.Fatalf("could not send committed message during HTTP: sent=%v err=%v", sent, err)
	}

	unblock()
	<-workerDone
	if !worked || workErr != nil || requests.Load() != 1 {
		t.Fatalf("worker did not finish once: worked=%v requests=%d err=%v", worked, requests.Load(), workErr)
	}
	err = db.QueryRow(ctx, `SELECT status, variables #>> '{state,dialog,generating}',
		state #>> '{messages,0,dialogsStatus}', state #>> '{messages,1,text}'
		FROM workflow.runs WHERE id=$1`, runID).Scan(&status, &generating, &replyStatus, &replyText)
	if err != nil || status != completed || generating != "false" || replyStatus != "accepted" || replyText != "Видео не найдено" {
		t.Fatalf("unexpected continuation: status=%q generating=%q reply=%q %q err=%v", status, generating, replyStatus, replyText, err)
	}

	// Simulate lease expiry after a worker reserved a POST and lost its result.
	message.Id = secondID
	if err := m.applyMessage(ctx, message, service, secondEventID); err != nil {
		t.Fatal(err)
	}
	claimed, alreadyStarted, err := claimHTTPRun(ctx, db, "")
	if err != nil || claimed == nil || alreadyStarted {
		t.Fatalf("could not reserve new request: claimed=%v alreadyStarted=%v err=%v", claimed != nil, alreadyStarted, err)
	}
	exec("UPDATE workflow.runs SET next_http_request_at=now() WHERE id=$1", claimed.ID)
	recovered, err := processHTTPRun(ctx, db, claimed.ID)
	if err != nil || recovered == nil || recovered.Status != completed || requests.Load() != 1 {
		t.Fatalf("could not recover expired lease without resending: requests=%d err=%v", requests.Load(), err)
	}
	if got := recovered.Data.Messages[1].Text; got != "Результат запроса неизвестен" {
		t.Fatalf("expired lease took the wrong branch: %q", got)
	}
}
