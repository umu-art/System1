package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestHTTPRequestsPerMinute(t *testing.T) {
	for _, raw := range []string{"0", "-1", "1.5", "2147483648"} {
		t.Setenv(httpLimitEnv, raw)
		if _, err := HTTPRequestsPerMinute(); err == nil {
			t.Fatalf("accepted invalid limit %q", raw)
		}
	}
	t.Setenv(httpLimitEnv, "")
	if n, err := HTTPRequestsPerMinute(); n != 600 || err != nil {
		t.Fatalf("default: %d %v", n, err)
	}
}

func TestHTTPBudgetCountsPollAndRetries(t *testing.T) {
	var sent atomic.Int32
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer api.Close()
	setHTTPTestClient(t, api.Client())

	left := 2
	reserve := func(context.Context) error {
		if left == 0 {
			return errHTTPQuotaExceeded
		}
		left--
		return nil
	}
	g := graph{
		"poll": {Type: "poll_http", Metadata: json.RawMessage(fmt.Sprintf(`{"request":{"url":%q,"response":{"type":"json"}},"success_when":"true","on":{"error":"end"}}`, api.URL))},
		"call": {Type: "http", Metadata: json.RawMessage(fmt.Sprintf(`{"method":"GET","url":%q,"retry":{"max_attempts":5,"delay_ms":0},"on":{"error":"end"}}`, api.URL))},
		"end":  {Type: "send_message", Metadata: json.RawMessage(`{"text":"Stopped"}`)},
	}
	r := newRun("test", "", "poll", g)
	if err := r.beginHTTPPoll("poll", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.resumeHTTPPoll(t.Context(), reserve); err != nil || sent.Load() != 1 || r.Status != waitingHTTP {
		t.Fatalf("first poll: %v, %v", r.Status, err)
	}
	next, port, err := r.executeHTTP(t.Context(), "call", "", false, reserve)
	res := r.Data.Results["call"].(map[string]any)
	if err != nil || next != "end" || port != "error" || sent.Load() != 2 || res["attempts"] != 1 || res["error"] != errHTTPQuotaExceeded.Error() {
		t.Fatalf("retry was not limited: %q %q %v requests=%d result=%v", next, port, err, sent.Load(), res)
	}
	if err := r.resumeHTTPPoll(t.Context(), reserve); err != nil {
		t.Fatal(err)
	}
	res = r.Data.Results["poll"].(map[string]any)
	if sent.Load() != 2 || r.Status != completed || r.NextHTTPPollAt != nil || res["attempts"] != 0 || res["checks"] != 1 || res["error"] != errHTTPQuotaExceeded.Error() {
		t.Fatalf("unexpected poll after limit: %s %v, requests=%d", r.Status, res, sent.Load())
	}
	_, _, err = r.executeHTTP(t.Context(), "call", "", false, func(context.Context) error { return errHTTPQuotaUnavailable })
	res = r.Data.Results["call"].(map[string]any)
	if err != nil || sent.Load() != 2 || res["attempts"] != 0 || res["error"] != errHTTPQuotaUnavailable.Error() {
		t.Fatalf("budget unavailable: %v %v", err, res)
	}
}

func waitForHTTPTestWindow(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	// Avoid straddling a real clock boundary while testing the shared quota.
	var now time.Time
	if err := db.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	if now.Second() >= 58 {
		time.Sleep(now.Truncate(time.Minute).Add(time.Minute).Sub(now) + 10*time.Millisecond)
	}
}

func TestHTTPBudgetSharedByWorkers(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL must point to a migrated PostgreSQL test database")
	}
	t.Setenv(httpLimitEnv, "5")
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	other, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'HTTP','Limit',$2)", owner, owner+"@example.invalid")
	defer exec("DELETE FROM owners.owners WHERE id=$1", owner)
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$3,'First'),($2,$3,'Second')", a, b, owner)
	defer exec("DELETE FROM owners.services WHERE owner_id=$1", owner)
	defer exec("DELETE FROM workflow.http_limits WHERE service_id IN ($1,$2)", a, b)
	waitForHTTPTestWindow(t, db)
	pools := []*pgxpool.Pool{db, other}
	const n = 24
	results := make(chan error, n)
	for i := range n {
		go func() { results <- serviceHTTPBudget(pools[i%2], a)(ctx) }()
	}
	ok := 0
	for range n {
		switch err := <-results; {
		case err == nil:
			ok++
		case !errors.Is(err, errHTTPQuotaExceeded):
			t.Errorf("budget: %v", err)
		}
	}
	if ok != 5 {
		t.Fatalf("allowed %d of %d, want 5", ok, n)
	}
	if err := serviceHTTPBudget(other, b)(ctx); err != nil {
		t.Fatalf("unrelated service: %v", err)
	}
	exec("UPDATE workflow.http_limits SET window_start=window_start-interval '1 minute' WHERE service_id=$1", a)
	if err := serviceHTTPBudget(db, a)(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := other.QueryRow(ctx, "SELECT attempts FROM workflow.http_limits WHERE service_id=$1", a).Scan(&count); err != nil || count != 1 {
		t.Fatalf("next minute: %d %v", count, err)
	}
	if err := serviceHTTPBudget(db, uuid.NewString())(ctx); !errors.Is(err, errHTTPQuotaUnavailable) {
		t.Fatalf("expected closed budget on storage error: %v", err)
	}
}
