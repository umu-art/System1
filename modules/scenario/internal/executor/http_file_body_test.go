package executor

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"system1/scenario/internal/workflowhttp"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestHTTPRequestFiles(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	db, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := withCredentialDB(t.Context(), db)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, service, otherService := uuid.NewString(), uuid.NewString(), uuid.NewString()
	dialog, otherDialog := uuid.NewString(), uuid.NewString()
	defer exec("DELETE FROM owners.owners WHERE id=$1", owner)
	defer exec("DELETE FROM owners.services WHERE owner_id=$1", owner)
	defer exec("DELETE FROM workflow.http_limits WHERE service_id=$1", service)
	defer exec("DELETE FROM dialogs.dialogs WHERE service_id=$1", service)
	defer exec("DELETE FROM files.files WHERE service_id IN ($1,$2)", service, otherService)
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'File','Test',$2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$3,'Files'),($2,$3,'Other')", service, otherService, owner)
	exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES ($1,$3,'private'),($2,$3,'private')", dialog, otherDialog, service)
	photo, shared := uuid.NewString(), uuid.NewString()
	foreign, private, removed, large := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	data := map[string][]byte{photo: bytes.Repeat([]byte{0, 255, 42}, 400000), shared: []byte("shared")}
	const insert = `INSERT INTO files.files(id,service_id,dialog_id,name,kind,mime_type,size,removed)
  VALUES ($1,$2,$3,$4,'photo','image/png',$5,$6)`
	exec(insert, photo, service, dialog, "photo.png", len(data[photo]), false)
	exec(insert, shared, service, nil, "shared.png", len(data[shared]), false)
	exec(insert, foreign, otherService, nil, "foreign", 2, false)
	exec(insert, private, service, otherDialog, "private", 2, false)
	exec(insert, removed, service, dialog, "removed", 2, true)
	exec(insert, large, service, dialog, "large", maxHTTPFile, false)

	var reads, posts, forms atomic.Int32
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		reads.Add(1)
		q := req.URL.Query()
		blob, ok := data[q.Get("id")]
		if !ok || req.Method != "GET" || req.URL.Path != "/internal/files/file/content" || q.Get("serviceId") != service || req.Header.Get("Authorization") != "" {
			t.Errorf("wrong file request: %s", req.URL)
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(blob)))
		_, _ = w.Write(blob)
	}))
	defer files.Close()
	t.Setenv("FILES_URL", files.URL)
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		posts.Add(1)
		if req.Method != "POST" || req.ContentLength <= 0 || req.Header.Get("Authorization") != "Bearer test" || req.Header.Get(externalFetchHeader) != externalFetchValue {
			t.Error("invalid provider headers")
		}
		switch req.URL.Path {
		case "/raw":
			got, err := io.ReadAll(req.Body)
			if err != nil || !bytes.Equal(got, data[photo]) || req.Header.Get("Content-Type") != "image/png" {
				t.Errorf("raw body mismatch: %d bytes, %v", len(got), err)
			}
		case "/form":
			if err := req.ParseMultipartForm(4 << 20); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			parts := req.MultipartForm.File["image[]"]
			if len(parts) != 2 || req.FormValue("prompt") != "Привет" || req.FormValue("n") != "2" || req.FormValue("api_key") != "private-key" {
				t.Error("wrong form fields")
				return
			}
			for i, id := range []string{photo, shared} {
				part := parts[i]
				stream, err := part.Open()
				if err != nil {
					t.Error(err)
					return
				}
				blob, err := io.ReadAll(stream)
				stream.Close()
				if err != nil || !bytes.Equal(blob, data[id]) || part.Header.Get("Content-Type") != "image/png" || part.Filename != []string{"photo.png", "shared.png"}[i] {
					t.Errorf("wrong file %d: %s, %v", i, part.Filename, err)
				}
			}
			if forms.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
		default:
			t.Error("unexpected provider request")
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer provider.Close()
	setHTTPTestClient(t, provider.Client())
	t.Setenv(httpCredentialEncryptionKey, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	box, err := workflowhttp.CredentialBox(httpCredentialEncryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	defer exec("DELETE FROM workflow.http_credentials WHERE service_id=$1", service)
	exec("INSERT INTO workflow.http_credentials(service_id,owner_id,origin,name,secret) VALUES ($1,$2,$3,'ai_key',$4)", service, owner, provider.URL, box.Seal(nil, nil, []byte("private-key"), credentialScope(service, owner, provider.URL, "ai_key")))
	r := newRun("run", "", "job", graph{})
	r.ServiceID = service
	r.Recipient.DialogID = dialog
	r.Data.Results["ask"] = map[string]any{"text": "Привет", "fileIds": []any{photo, shared}}
	run := func(path, body, want string) {
		t.Helper()
		meta := fmt.Sprintf(`{"method":"POST","url":%q,"body":%s,"response":{"type":"json"},
   "headers":{"Authorization":"Bearer test"},"retry":{"max_attempts":2,"delay_ms":0,"allow_non_idempotent":true},
   "on":{"success":"done","error":"failed"}}`, provider.URL+path, body)
		r.Graph["job"] = block{Type: "http", Metadata: json.RawMessage(meta)}
		next, _, err := r.executeHTTP(ctx, "job", "", false, serviceHTTPBudget(db, service))
		if err != nil || next != want {
			t.Fatalf("body=%s next=%s result=%v err=%v", body, next, r.Data.Results["job"], err)
		}
	}
	run("/raw", `{"type":"file","value":{"$cel":"steps.ask.result.fileIds[0]"}}`, "done")
	run("/form", `{"type":"multipart","value":{"fields":{"prompt":{"$cel":"steps.ask.result.text"},"n":2,"api_key":{"$secret":"ai_key"}},"files":{"image[]":{"$cel":"steps.ask.result.fileIds"}}}}`, "done")
	for _, bad := range []string{private, foreign, removed, large, uuid.NewString(), "invalid"} {
		run("/form", fmt.Sprintf(`{"type":"multipart","value":{"files":{"image":[%q,%q]}}}`, photo, bad), "failed")
	}
	if reads.Load() != 5 || posts.Load() != 3 || forms.Load() != 2 {
		t.Fatalf("reads=%d posts=%d forms=%d", reads.Load(), posts.Load(), forms.Load())
	}
}
