package executor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	dialogsapi "s1_dialogs_api/models"
	filesapi "s1_files_api/models"
)

func TestMessageAttachments(t *testing.T) {
	id := uuid.NewString()
	r := newRun("run", "", "reply", nil)
	r.Recipient.DialogID = uuid.NewString()
	r.Data.Results["get"] = map[string]any{"body": map[string]any{"id": id, "kind": "document"}}
	r.Data.Results["ask"] = map[string]any{"text": "", "fileIds": []any{}}
	for _, tc := range []struct {
		meta    string
		want    []string
		invalid bool
	}{
		{`{"text":{"ref":"ask.result.text"},"fileIds":[{"ref":"get.result.body.id"}]}`, []string{id}, false},
		{`{"media":{"ref":"get.result.body"}}`, []string{id}, false},
		{`{"fileIds":[{"ref":"get.result.body.id"}]}`, []string{id}, false},
		{`{"text":"ok","fileIds":{"ref":"ask.result.fileIds"}}`, nil, false},
		{`{"fileIds":{"ref":"ask.result.fileIds"}}`, nil, true},
		{`{"fileIds":[{"ref":"get.result.body.kind"}]}`, nil, true},
	} {
		var p parameters
		if err := json.Unmarshal([]byte(tc.meta), &p); err != nil {
			t.Fatal(err)
		}
		msg, err := r.message(p, "")
		if (err != nil) != tc.invalid || !slices.Equal(msg.FileIDs, tc.want) {
			t.Errorf("%s: got %v, %v", tc.meta, msg.FileIDs, err)
		}
	}
}

func TestFileUploadFailureDoesNotRepeatProvider(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte{255, 0, 1})
	}))
	defer upstream.Close()
	setHTTPTestClient(t, upstream.Client())
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Query().Get("kind") != "document" {
			t.Error("wrong default kind")
		}
		http.Error(w, "private details", 503)
	}))
	defer files.Close()
	meta := fmt.Sprintf(`{"method":"GET","url":%q,"response":{"type":"file"},"retry":{"max_attempts":3},"on":{"error":"fallback"}}`, upstream.URL)
	r := newRun("run", "", "get", graph{"get": {Type: "http", Metadata: json.RawMessage(meta)}})
	r.ServiceID = uuid.NewString()
	for _, tc := range []struct {
		dialog, base string
		calls        int32
	}{
		{"", files.URL, 0}, {uuid.NewString(), "", 0}, {uuid.NewString(), files.URL, 1},
	} {
		r.Recipient.DialogID = tc.dialog
		t.Setenv("FILES_URL", tc.base)
		next, port, err := r.executeHTTP(t.Context(), "get", "", false, allowHTTPAttempt)
		result := r.Data.Results["get"].(map[string]any)
		if err != nil || next != "fallback" || port != "error" || result["body"] != nil || calls.Load() != tc.calls {
			t.Fatalf("unexpected failure: %v %v %v %v", next, port, err, result)
		}
		if tc.calls == 1 && (result["status"] != float64(200) || result["error"] != "File upload returned HTTP 503") {
			t.Fatalf("unexpected upload result: %v", result)
		}
	}
}

func TestFileUploadRejectsEmptyAndOversizedStreams(t *testing.T) {
	var complete atomic.Bool
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := io.Copy(io.Discard, req.Body); err == nil {
			complete.Store(true)
		}
	}))
	t.Setenv("FILES_URL", files.URL)
	r := run{ServiceID: uuid.NewString(), Recipient: participant{DialogID: uuid.NewString()}}
	target, err := r.fileUploadURL("", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, maxHTTPFile + 1} {
		res := &http.Response{ContentLength: -1, Body: io.NopCloser(bytes.NewReader(make([]byte, n)))}
		if got := uploadHTTPFile(t.Context(), target, res, emptyHTTPResult()); got.port != "error" {
			t.Errorf("accepted %d bytes", n)
		}
	}
	files.Close()
	if complete.Load() {
		t.Fatal("empty or truncated file sent as complete")
	}
}

func TestDialogFileFlow(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, service, dialog, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	incoming, shared, foreign, download := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	defer exec("DELETE FROM owners.owners WHERE id=$1", owner)
	defer exec("DELETE FROM owners.services WHERE id=$1", service)
	defer exec("DELETE FROM workflow.http_limits WHERE service_id=$1", service)
	defer exec("DELETE FROM dialogs.dialogs WHERE service_id=$1", service)
	defer exec("DELETE FROM files.files WHERE service_id=$1", service)
	defer exec("DELETE FROM workflow.runs WHERE service_id=$1", service)
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'File','Test',$2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$2,'Files')", service, owner)
	exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES ($1,$3,'private'),($2,$3,'private')", dialog, other, service)
	const insertFile = "INSERT INTO files.files(id,service_id,dialog_id,kind,mime_type,size) VALUES ($1,$2,$3,'document','application/octet-stream',$4)"
	exec(insertFile, incoming, service, dialog, 5)
	exec(insertFile, shared, service, nil, 5)
	exec(insertFile, foreign, service, other, 5)

	data := bytes.Repeat([]byte{0, 255}, maxHTTPBody)
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get(externalFetchHeader) != externalFetchValue || req.Header.Get("Authorization") != "upstream" {
			t.Error("wrong upstream headers")
		}
		w.Header().Set("Content-Type", "video/mp4; charset=binary")
		_, _ = w.Write(data)
	}))
	defer source.Close()
	setHTTPTestClient(t, source.Client())
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		body, err := io.ReadAll(req.Body)
		if err != nil || !bytes.Equal(body, data) || req.Method != "POST" || req.URL.Path != "/internal/files/file/upload" ||
			req.Header.Get("Content-Type") != "application/octet-stream" || req.Header.Get("Authorization") != "" ||
			q.Get("serviceId") != service || q.Get("dialogId") != dialog || q.Get("mimeType") != "video/mp4" || q.Get("kind") != "video" || q.Get("name") != "video.mp4" {
			t.Errorf("wrong file upload: %s (%d bytes, %v)", req.URL, len(body), err)
			w.WriteHeader(400)
			return
		}
		if _, err := db.Exec(ctx, insertFile, download, service, dialog, len(data)); err != nil {
			t.Error(err)
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: download, ServiceId: service, DialogId: dialog, Kind: "video", MimeType: "video/mp4", Name: "video.mp4", Size: int64(len(body))})
	}))
	defer files.Close()
	t.Setenv("FILES_URL", files.URL)
	r := newRun(uuid.NewString(), uuid.NewString(), "ask", graph{
		"ask":     {Type: "wait_message", Metadata: json.RawMessage(`{"next":"echo"}`)},
		"echo":    {Type: "send_message", Metadata: json.RawMessage(`{"fileIds":{"ref":"ask.result.fileIds"},"next":"get"}`)},
		"get":     {Type: "http", Metadata: json.RawMessage(fmt.Sprintf(`{"method":"GET","url":%q,"headers":{"Authorization":"upstream"},"response":{"type":"file","kind":"video","name":"video.mp4"},"on":{"success":"blocked"}}`, source.URL))},
		"blocked": {Type: "send_message", Metadata: json.RawMessage(fmt.Sprintf(`{"fileIds":[%q,%q],"next":"reply"}`, shared, foreign))},
		"reply":   {Type: "send_message", Metadata: json.RawMessage(fmt.Sprintf(`{"text":"Готово","fileIds":[{"ref":"get.result.body.id"},%q]}`, shared))},
	})
	r.ServiceID = service
	r.Recipient = participant{DialogID: dialog, ClientID: uuid.NewString()}
	r.advance(ctx, "")
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := insertRun(ctx, tx, r, service, nil); err != nil {
			return err
		}
		msg := dialogsapi.MessageDto{DialogId: dialog, ClientId: r.Recipient.ClientID, FileIds: []string{shared, foreign, incoming}}
		_, err := routeMessage(ctx, tx, msg, service, uuid.NewString())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := workOneHTTPRequest(ctx, db); err != nil || !ok {
		t.Fatalf("HTTP worker: %v %v", ok, err)
	}
	replies := make(chan dialogsapi.CreateMessageRequest, 3)
	dialogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var reply dialogsapi.CreateMessageRequest
		if err := json.NewDecoder(req.Body).Decode(&reply); err != nil || req.URL.Path != "/internal/dialogs/message" || reply.DialogId != dialog || reply.Direction != "outbound" {
			t.Errorf("wrong reply: %+v %v", reply, err)
		}
		replies <- reply
		w.WriteHeader(201)
	}))
	defer dialogs.Close()
	m := Messaging{db: db, dialogs: dialogsClient{baseURL: dialogs.URL, http: dialogs.Client()}}
	for i := range 3 {
		if ok, err := m.sendReply(ctx); err != nil || !ok {
			t.Fatalf("reply %d: %v %v", i, ok, err)
		}
	}
	if len(replies) != 2 {
		t.Fatalf("got %d replies", len(replies))
	}
	first, last := <-replies, <-replies
	if first.Text != "" || !slices.Equal(first.FileIds, []string{shared, incoming}) || last.Text != "Готово" || !slices.Equal(last.FileIds, []string{download, shared}) {
		t.Fatalf("unexpected replies: %+v %+v", first, last)
	}
	saved, err := scanRun(db.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow.runs r WHERE r.id=$1", r.ID))
	if err != nil || saved.Status != completed || saved.Data.Messages[1].DialogsStatus != "rejected" || saved.Data.Messages[2].DialogsStatus != "accepted" {
		t.Fatalf("unexpected run: %+v %v", saved, err)
	}
	metadata := saved.Data.Results["ask"].(map[string]any)["files"].([]any)
	if len(metadata) != 2 || metadata[0].(map[string]any)["id"] != shared || metadata[1].(map[string]any)["id"] != incoming {
		t.Fatalf("unexpected file metadata order: %v", metadata)
	}
	f := metadata[1].(map[string]any)
	if f["kind"] != "document" || f["mimeType"] != "application/octet-stream" || f["name"] != "" || f["size"] != float64(5) {
		t.Fatalf("missing file metadata: %v", f)
	}
}
