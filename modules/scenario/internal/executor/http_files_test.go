package executor

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	filesapi "s1_files_api/models"
)

func TestOversizedImportDoesNotReturnID(t *testing.T) {
	service, dialog := uuid.NewString(), uuid.NewString()
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: uuid.NewString(), Kind: "document", ServiceId: service, DialogId: dialog, Size: maxHTTPFile + 1})
	}))
	defer files.Close()
	t.Setenv("FILES_URL", files.URL)
	r := newRun("run", "", "job", graph{})
	r.ServiceID = service
	r.Recipient.DialogID = dialog
	var p httpParameters
	p.Response.Files = []httpFileSource{{Source: "response.body"}}
	ids, err := r.downloadHTTPFiles(t.Context(), p, "", map[string]any{"body": "https://8.8.8.8/video"})
	if err == nil || !strings.Contains(err.Error(), "20 MiB") || len(ids) != 0 {
		t.Fatalf("oversized import: %v %v", ids, err)
	}
}

func TestQueuedResponseFiles(t *testing.T) {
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, service, dialog := uuid.NewString(), uuid.NewString(), uuid.NewString()
	defer exec("DELETE FROM owners.owners WHERE id=$1", owner)
	defer exec("DELETE FROM owners.services WHERE id=$1", service)
	defer exec("DELETE FROM workflow.http_limits WHERE service_id=$1", service)
	defer exec("DELETE FROM workflow.runs WHERE service_id=$1", service)
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'File','Test',$2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$2,'Files')", service, owner)
	for _, mode := range []string{"http", "poll_http", "interrupted"} {
		t.Run(mode, func(t *testing.T) {
			ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
			var generations, gets atomic.Int32
			last := make(chan struct{})
			provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/job" {
					n := generations.Add(1)
					if req.Header.Get("Authorization") != "private" {
						t.Error("missing provider credential")
					}
					base := "https://8.8.8.8"
					fmt.Fprintf(w, `{"ready":%t,"text":"caption","images":[{"url":%q},{"url":%q}],"pdf":%q,"audioContent":"SUQz/w=="}`, mode != "poll_http" || n > 1, base+"/first", base+"/second?sig=a%2Bb", base+"/report")
					return
				}
				t.Error("workflow fetched a response URL instead of delegating import")
			}))
			defer provider.Close()
			setHTTPTestClient(t, provider.Client())
			files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				gets.Add(1)
				if req.URL.Path == "/internal/files/file/upload" {
					q := req.URL.Query()
					data, err := io.ReadAll(req.Body)
					if err != nil || string(data) != "ID3\xff" || req.Method != "POST" || req.Header.Get("Authorization") != "" || req.Header.Get("Content-Type") != "application/octet-stream" ||
						q.Get("serviceId") != service || q.Get("dialogId") != dialog || q.Get("kind") != "audio" || q.Get("mimeType") != "audio/mpeg" || q.Get("name") != "speech.mp3" {
						t.Error("unexpected audio upload")
					}
					w.WriteHeader(201)
					_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: ids[3], Kind: "audio", ServiceId: service, DialogId: dialog, Size: 4})
					return
				}
				var job filesapi.ImportFileRequest
				if err := json.NewDecoder(req.Body).Decode(&job); err != nil || req.URL.Path != "/internal/files/file/import" || req.Method != "POST" || job.ServiceId != service || job.DialogId != dialog || len(job.Source.Headers) != 0 || req.Header.Get("Authorization") != "" {
					t.Error("unexpected file import")
					w.WriteHeader(400)
					return
				}
				u, err := url.Parse(job.Source.Url)
				if err != nil || u.Host != "8.8.8.8" {
					t.Error("bad source")
					return
				}
				index := slices.Index([]string{"/first", "/second", "/report"}, u.Path)
				if index < 0 {
					t.Error("bad file path")
					return
				}
				if index == 0 {
					select {
					case <-last:
					case <-time.After(3 * time.Second):
						t.Error("imports were not concurrent")
					}
				}
				if index == 1 && u.RawQuery != "sig=a%2Bb" {
					t.Error("changed signed query")
				}
				kind := string(job.Kind)
				if index == 2 {
					if kind != "document" {
						t.Error("invalid document kind")
					}
					close(last)
				} else if kind != "photo" {
					t.Error("invalid image kind")
				}
				w.WriteHeader(201)
				_ = json.NewEncoder(w).Encode(filesapi.FileDto{Id: ids[index], Kind: filesapi.FileKind(kind), ServiceId: service, DialogId: dialog, Size: 1024})
			}))
			defer files.Close()
			t.Setenv("FILES_URL", files.URL)
			request := fmt.Sprintf(`"url":%q,"headers":{"Authorization":"private"},"response":{"type":"json","files":[{"source":"response.body.images.map(f, f.url)","kind":"photo"},{"source":"response.body.pdf"},{"source":"response.body.audioContent","encoding":"base64","kind":"audio","mimeType":"audio/mpeg","name":"speech.mp3"}]}`, provider.URL+"/job")
			const on = `"on":{"success":"reply","error":"failed"}`
			meta := `{"method":"POST",` + request + "," + on + "}"
			kind := "http"
			if mode == "poll_http" {
				kind = mode
				meta = `{"request":{` + request + `},"success_when":"response.body.ready",` + on + "}"
			}
			r := newRun(uuid.NewString(), uuid.NewString(), "job", graph{
				"job":    {Type: kind, Metadata: json.RawMessage(meta)},
				"reply":  {Type: "send_message", Metadata: json.RawMessage(`{"text":{"ref":"job.result.body.text"},"fileIds":{"ref":"job.result.fileIds"}}`)},
				"failed": {Type: "send_message", Metadata: json.RawMessage(`{"text":"error"}`)},
			})
			r.ServiceID = service
			r.Recipient = participant{DialogID: dialog, ClientID: uuid.NewString()}
			r.advance(ctx, "")
			if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { _, err := insertRun(ctx, tx, r, service, nil); return err }); err != nil {
				t.Fatal(err)
			}
			runWorker := func() {
				t.Helper()
				if found, err := workOneHTTPRequest(ctx, db); !found || err != nil {
					t.Fatalf("HTTP queue: %v %v", found, err)
				}
			}
			wantRequests := int32(1)
			if mode == "poll_http" {
				wantRequests = 2
				for i := range 2 {
					if i == 1 {
						exec("UPDATE workflow.runs SET next_http_poll_at=now() WHERE id=$1", r.ID)
					}
					if found, err := pollOneHTTPRun(ctx, db); !found || err != nil {
						t.Fatalf("poll: %v %v", found, err)
					}
					if i == 0 {
						if found, err := workOneHTTPRequest(ctx, db); found || err != nil {
							t.Fatalf("queued before success: %v %v", found, err)
						}
					}
				}
			} else {
				runWorker()
			}
			if generations.Load() != wantRequests || gets.Load() != 0 {
				t.Fatal("downloads should be queued after generation")
			}
			if mode == "interrupted" {
				if _, job, err := claimHTTPRequest(ctx, db); err != nil || !job.Files || job.AlreadyStarted {
					t.Fatalf("bad lease: %+v %v", job, err)
				}
				exec("UPDATE workflow.http_requests SET ready_at=now() WHERE run_id=$1", r.ID)
			}
			runWorker()
			saved, err := scanRun(db.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow.runs r WHERE r.id=$1", r.ID))
			if err != nil || saved.Status != completed || len(saved.Data.Messages) != 1 || generations.Load() != wantRequests {
				t.Fatalf("bad continuation: %v %v", saved, err)
			}
			msg := saved.Data.Messages[0]
			if mode == "interrupted" {
				if gets.Load() != 0 || msg.Text != "error" {
					t.Fatalf("replayed interrupted download: %+v", msg)
				}
			} else if gets.Load() != 4 || msg.Text != "caption" || !slices.Equal(msg.FileIDs, ids) {
				t.Fatalf("unexpected reply %+v: %v", msg, saved.Data.Results)
			}
		})
	}
}

func TestHTTPFileTimeout(t *testing.T) {
	t.Setenv("FILES_URL", "http://files.invalid")
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-req.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer slow.Close()
	t.Setenv("FILES_URL", slow.URL)
	r := newRun("run", "", "job", graph{"job": {Type: "http", Metadata: json.RawMessage(`{"timeout_ms":100,"response":{"type":"json","files":[{"source":"response.body"}]},"on":{"timeout":"late"}}`)}})
	r.ServiceID = uuid.NewString()
	r.Recipient.DialogID = uuid.NewString()
	r.Data.Results["job"] = map[string]any{"body": "https://8.8.8.8/slow"}
	next, port, err := r.executeHTTPFiles(t.Context(), "job", "", false)
	if err != nil || next != "late" || port != "timeout" {
		t.Fatalf("expected timeout, got %s %s %v", next, port, err)
	}
}

func TestHTTPFileSources(t *testing.T) {
	t.Setenv("FILES_URL", "http://files.invalid")
	var calls atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		http.Error(w, "private details", 502)
	}))
	defer source.Close()
	t.Setenv("FILES_URL", source.URL)
	r := newRun("run", "", "job", graph{"job": {Type: "http", Metadata: json.RawMessage(`{"response":{"type":"json","files":[{"source":"response.body"}]},"on":{"error":"failed","success":"done"}}`)}})
	r.ServiceID = uuid.NewString()
	r.Recipient.DialogID = uuid.NewString()
	for _, tc := range []struct {
		body any
		next string
		gets int32
	}{
		{[]any{}, "done", 0},
		{[]any{source.URL, "http://invalid"}, "failed", 0},
		{[]any{nil}, "failed", 0},
		{make([]any, 11), "failed", 0},
		{"https://127.0.0.1/file", "failed", 0},
		{"https://8.8.8.8/?signature=private", "failed", 1},
	} {
		result := map[string]any{"status": float64(200), "body": tc.body}
		r.Data.Results["job"] = result
		next, _, err := r.executeHTTPFiles(t.Context(), "job", "", false)
		if err != nil || next != tc.next || calls.Load() != tc.gets || result["status"] != float64(200) || strings.Contains(fmt.Sprint(result["error"]), "private") {
			t.Fatalf("wrong result: %v %v %v", next, result, err)
		}
		_, hasIDs := result["fileIds"]
		if hasIDs != (next == "done") {
			t.Fatalf("incorrect attachment list: %v", result)
		}
	}
}

func TestBase64FileSources(t *testing.T) {
	var calls atomic.Int32
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer files.Close()
	t.Setenv("FILES_URL", files.URL)
	r := newRun("run", "", "job", graph{"job": {Type: "http", Metadata: json.RawMessage(`{"response":{"type":"json","files":[{"source":"response.body","encoding":"base64","mimeType":"audio/mpeg","kind":"audio"}]},"on":{"error":"failed"}}`)}})
	r.ServiceID = uuid.NewString()
	r.Recipient.DialogID = uuid.NewString()
	for _, body := range []any{"", nil, "data:audio/mpeg;base64,QQ==", "private!", []any{"QQ==", "private!"}, strings.Repeat("A", maxHTTPBody+1)} {
		result := map[string]any{"body": body}
		r.Data.Results["job"] = result
		next, port, err := r.executeHTTPFiles(t.Context(), "job", "", false)
		if err != nil || next != "failed" || port != "error" || calls.Load() != 0 || result["fileIds"] != nil || strings.Contains(fmt.Sprint(result["error"]), "private") {
			t.Fatalf("unexpected result: %v %v %v %v", next, port, err, result["error"])
		}
	}
	job, err := r.base64FileJob(httpFileSource{Kind: "audio", MimeType: "audio/mpeg"}, "SUQz/w")
	if err != nil || string(job.data) != "ID3\xff" {
		t.Fatalf("unpadded Base64: %v", err)
	}
}
