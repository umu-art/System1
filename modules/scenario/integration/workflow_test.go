package integration

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	runapi "s1_workflow_engine_api/models"
	validatorapi "s1_workflow_validator_api/models"

	"system1/scenario/internal/executor"
	"system1/scenario/internal/validator"
)

func TestWorkflowServices(t *testing.T) {
	t.Setenv("ENGINE_PAYMENT_EVENT_TOKEN", strings.Repeat("e", 32))
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL must point to a migrated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	request := newWorkflowClient(t).request
	ownerID, serviceID, otherOwnerID, otherServiceID := seedOwner(t, ctx, db)
	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	validatorServer := httptest.NewServer(validator.NewServer(db, catalog))
	defer validatorServer.Close()
	call := func(method, path string, body, result any, status int) {
		t.Helper()
		request(t, validatorServer.URL, method, path, ownerID, body, result, status)
	}
	const listPath = "/api/workflow-validator/workflow/list"
	request(t, validatorServer.URL, "GET", listPath, "", nil, nil, 401)
	request(t, validatorServer.URL, "GET", listPath+"?userId="+ownerID, "", nil, nil, 401)
	call("GET", listPath+"?userId="+ownerID, nil, nil, 200)
	call("GET", listPath+"?userId="+otherOwnerID, nil, nil, 404)
	for _, query := range []string{"userId=", "userId=bad", "userId=%zz", "userId=" + ownerID + "&userId=" + ownerID} {
		call("GET", listPath+"?"+query, nil, nil, 400)
	}
	t.Run("readiness requires session verification", func(t *testing.T) {
		for _, key := range []string{"", "!", base64.StdEncoding.EncodeToString([]byte("short"))} {
			t.Setenv("JWT_PUBLIC_KEY", key)
			request(t, validatorServer.URL, "GET", "/healthz", "", nil, nil, 200)
			request(t, validatorServer.URL, "GET", "/readyz", "", nil, nil, 503)
			request(t, validatorServer.URL, "GET", listPath, ownerID, nil, nil, 503)
		}
	})
	request(t, validatorServer.URL, "GET", "/readyz", "", nil, nil, 200)

	var manifest validatorapi.WorkflowManifestDto
	call("GET", "/api/workflow-validator/workflow/block/metadata", nil, nil, 404)
	const manifestPath = "/api/workflow-validator/workflow/block/manifest"
	request(t, validatorServer.URL, "GET", manifestPath, "", nil, &manifest, 200)
	request(t, validatorServer.URL, "GET", manifestPath+"?serviceId="+serviceID, "", nil, nil, 401)
	call("GET", manifestPath+"?serviceId="+serviceID, nil, nil, 200)
	for _, kind := range []string{"http", "poll_http"} {
		found := false
		for _, entry := range manifest.BlockTypes {
			if entry.Type == kind && entry.Schema != "" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("manifest is missing %q", kind)
		}
	}
	call("POST", "/api/workflow-validator/workflow", map[string]string{"serviceId": otherServiceID}, nil, 404)

	var voice validatorapi.WorkflowDto
	var payment validatorapi.WorkflowDto
	for _, workflow := range []*validatorapi.WorkflowDto{&voice, &payment} {
		call("POST", "/api/workflow-validator/workflow", map[string]string{"serviceId": serviceID}, workflow, 201)
		if workflow.ServiceId != serviceID || workflow.WorkflowId == "" {
			t.Fatalf("unexpected workflow: %+v", workflow)
		}
	}
	var list validatorapi.WorkflowListDto
	call("GET", "/api/workflow-validator/workflow/list", nil, &list, 200)
	if len(list.Workflows) != 2 {
		t.Fatalf("expected two workflows, got %d", len(list.Workflows))
	}
	var otherList validatorapi.WorkflowListDto
	request(t, validatorServer.URL, "GET", "/api/workflow-validator/workflow/list", otherOwnerID, nil, &otherList, 200)
	if len(otherList.Workflows) != 0 {
		t.Fatalf("another user can see the workflows: %+v", otherList)
	}
	voicePath := "/api/workflow-validator/workflow/" + voice.WorkflowId
	request(t, validatorServer.URL, "GET", voicePath, "", nil, nil, 401)
	request(t, validatorServer.URL, "GET", voicePath, otherOwnerID, nil, nil, 404)
	call("GET", voicePath, nil, &voice, 200)
	call("PUT", voicePath, map[string]string{"serviceId": serviceID}, &voice, 200)
	call("PUT", voicePath, map[string]string{"serviceId": otherServiceID}, nil, 404)

	batch, err := os.ReadFile(repoPath("docs", "workflow", "workflow.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	call("POST", voicePath+"/bulk/block", json.RawMessage(batch), nil, 204)

	var validation validatorapi.ValidationErrorDto
	call("POST", voicePath+"/bulk/block", graphBatch(
		block("temp", "send_message", `{"text":"valid"}`),
		block("broken", "command", `{"command":"/bad","scope":"entry","next":"missing"}`),
	), &validation, 422)
	if validation.Error != "VALIDATION_ERROR" || !strings.Contains(validation.Message, "missing") {
		t.Fatalf("unexpected error: %+v", validation)
	}
	call("GET", voicePath+"/block?blockId=temp", nil, nil, 404)
	call("DELETE", voicePath+"/block?blockId=voice.wait_text", nil, &validation, 422)
	call("GET", voicePath+"/block?blockId=voice.wait_text", nil, nil, 200)
	call("POST", voicePath+"/bulk/block", graphBatch(block("temp", "send_message", `{"text":"valid"}`)), nil, 204)
	call("DELETE", voicePath+"/block?blockId=temp", nil, nil, 200)

	var blocks validatorapi.WorkflowBlockListDto
	call("GET", voicePath+"/block/list", nil, &blocks, 200)
	if blocks.ServiceId != serviceID || len(blocks.Blocks) != 8 {
		t.Fatalf("unexpected block snapshot: service %q, %d blocks", blocks.ServiceId, len(blocks.Blocks))
	}

	// Use a deterministic provider failure for the run and snapshot assertions.
	call("PUT", voicePath+"/block?blockId=voice.generate", validatorapi.UpdateWorkflowBlockRequest{
		Type: "handoff_support", Metadata: `{"next":"voice.deliver","onError":"voice.failed"}`,
	}, nil, 200)

	runID, paymentRunID, canceledRunID, transferRunID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	offlineRunID := uuid.NewString()
	defer func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM workflow.runs WHERE id IN ($1, $2, $3, $4, $5)", runID, paymentRunID, canceledRunID, transferRunID, offlineRunID); err != nil {
			t.Error(err)
		}
	}()
	startBody := runapi.StartWorkflowRunRequest{RunId: runID, WorkflowId: voice.WorkflowId, EntryBlockId: "voice.start"}
	engine := startExecutor(t, dsn)
	request(t, engine.URL, "GET", "/readyz", "", nil, nil, 200)
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, runapi.StartWorkflowRunRequest{
		RunId: paymentRunID, WorkflowId: payment.WorkflowId, EntryBlockId: "start",
	}, nil, 404)
	savedRun := func(id string) persistedRun {
		t.Helper()
		var saved persistedRun
		err := db.QueryRow(ctx, `SELECT variables->'input', variables->'state', state->'results', state->'messages'
            FROM workflow.runs WHERE id = $1`, id).Scan(&saved.Input, &saved.State, &saved.Results, &saved.Messages)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	var state runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow-engine/run", "", startBody, nil, 401)
	request(t, engine.URL, "POST", "/api/workflow-engine/run", otherOwnerID, startBody, nil, 404)
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, startBody, &state, 200)
	saved := savedRun(runID)
	if state.Status != "waiting_message" || state.BlockId != "voice.wait_text" || len(saved.Messages) != 1 || saved.Messages[0].DialogsStatus != "" {
		t.Fatalf("run did not wait for text: %+v", state)
	}
	var response map[string]json.RawMessage
	request(t, engine.URL, "GET", "/api/workflow-engine/run/"+runID, ownerID, nil, &response, 200)
	for _, key := range []string{"input", "state", "results", "messages"} {
		if _, exists := response[key]; exists {
			t.Fatalf("internal field %q appeared in the run response", key)
		}
	}

	var updated validatorapi.WorkflowBlockDto
	call("PUT", voicePath+"/block?blockId=voice.failed", validatorapi.UpdateWorkflowBlockRequest{
		Type: "send_message", Metadata: `{"text":"edited after the run started"}`,
	}, &updated, 200)
	if updated.Id != "voice.failed" {
		t.Fatalf("wrong updated block: %+v", updated)
	}

	// The new HTTP server and connection pool recover the run from PostgreSQL.
	engine.Close()
	engine = startExecutor(t, dsn)
	runPath := "/api/workflow-engine/run/" + runID
	request(t, engine.URL, "GET", runPath, "", nil, nil, 401)
	request(t, engine.URL, "GET", runPath, otherOwnerID, nil, nil, 404)
	request(t, engine.URL, "POST", runPath+"/events", otherOwnerID,
		runapi.WorkflowTextEvent{EventId: uuid.NewString(), Text: "Чужой ответ"}, nil, 404)
	state = runapi.WorkflowRunDto{}
	request(t, engine.URL, "GET", runPath, ownerID, nil, &state, 200)
	if state.Status != "waiting_message" || state.BlockId != "voice.wait_text" {
		t.Fatalf("waiting state lost after restart: %+v", state)
	}
	event := runapi.WorkflowTextEvent{EventId: uuid.NewString(), Text: "Да"}
	request(t, engine.URL, "POST", runPath+"/events", ownerID, event, &state, 200)
	if state.Status != "waiting_message" || len(savedRun(runID).Messages) != 2 {
		t.Fatalf("short text did not take retry branch: %+v", state)
	}
	sameEvent := event
	sameEvent.Text = "Ответ с изменённым содержимым"
	request(t, engine.URL, "POST", runPath+"/events", ownerID, sameEvent, nil, 409)

	event = runapi.WorkflowTextEvent{EventId: uuid.NewString(), Text: "Привет, Александр!"}
	var parallel sync.WaitGroup
	for range 2 {
		parallel.Go(func() {
			var completed runapi.WorkflowRunDto
			request(t, engine.URL, "POST", runPath+"/events", ownerID, event, &completed, 200)
			if completed.Status != "completed" {
				t.Errorf("unexpected status after resuming run: %+v", completed)
			}
		})
	}
	parallel.Wait()
	state = runapi.WorkflowRunDto{}
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, startBody, &state, 200)
	saved = savedRun(runID)
	if state.Status != "completed" || state.BlockId != "" || saved.Input["text"] != event.Text || len(saved.Messages) != 3 ||
		saved.Results["voice.generate"]["code"] != "handoff_unavailable" || saved.Messages[2].Text != "Озвучить текст не удалось. Чтобы попробовать ещё раз, отправьте /voice." {
		t.Fatalf("start retry changed run: %+v", state)
	}

	state = runapi.WorkflowRunDto{}
	paymentPath := "/api/workflow-validator/workflow/" + payment.WorkflowId
	call("POST", paymentPath+"/bulk/block", graphBatch(
		block("start", "command", `{"command":"/order","scope":"entry","next":"pay"}`),
		block("pay", "wait_payment", `{"paymentId":"test-payment","onSucceeded":"set","onCanceled":"cancel"}`),
		block("set", "set_value", `{"ref":"state.balance","value":1,"next":"credit"}`),
		block("credit", "add_value", `{"ref":"state.balance","value":2,"next":"done"}`),
		block("done", "send_message", `{"text":"Оплачено"}`),
		block("cancel", "send_message", `{"text":"Отмена"}`),
	), nil, 204)

	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, runapi.StartWorkflowRunRequest{
		RunId: paymentRunID, WorkflowId: payment.WorkflowId, EntryBlockId: "start",
	}, &state, 200)
	if state.Status != "waiting_payment" {
		t.Fatalf("did not wait for payment: %+v", state)
	}

	request(t, engine.URL, "POST", "/api/workflow-engine/run/"+paymentRunID+"/events", ownerID, runapi.SalesWorkflowEvent{Id: uuid.NewString(), PaymentId: "test-payment", PaymentStatus: "succeeded"}, nil, 403)
	paymentEvents := "/api/workflow-engine/payments/" + paymentRunID
	request(t, engine.URL, "POST", paymentEvents, "", runapi.SalesWorkflowEvent{ServiceId: serviceID,
		Id: uuid.NewString(), PaymentId: "incorrect", PaymentStatus: "succeeded",
	}, nil, 409)
	request(t, engine.URL, "POST", paymentEvents, "", runapi.SalesWorkflowEvent{ServiceId: serviceID,
		Id: uuid.NewString(), PaymentId: "test-payment", PaymentStatus: "succeeded",
	}, &state, 200)
	state = runapi.WorkflowRunDto{}
	request(t, engine.URL, "GET", "/api/workflow-engine/run/"+paymentRunID, ownerID, nil, &state, 200)
	saved = savedRun(paymentRunID)
	if state.Status != "completed" || saved.State["balance"] != float64(3) || saved.Results["pay"]["status"] != "succeeded" {
		t.Fatalf("unexpected paid run: %+v", state)
	}

	var canceled runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, runapi.StartWorkflowRunRequest{
		RunId: canceledRunID, WorkflowId: payment.WorkflowId, EntryBlockId: "start",
	}, &canceled, 200)
	request(t, engine.URL, "POST", "/api/workflow-engine/payments/"+canceledRunID, "", runapi.SalesWorkflowEvent{ServiceId: serviceID,
		Id: uuid.NewString(), PaymentId: "test-payment", PaymentStatus: "canceled",
	}, &canceled, 200)
	saved = savedRun(canceledRunID)
	if canceled.Status != "completed" || len(saved.State) != 0 || len(saved.Messages) != 1 || saved.Messages[0].Text != "Отмена" {
		t.Fatalf("unexpected canceled run: %+v", canceled)
	}

	transferStart := runapi.StartWorkflowRunRequest{RunId: transferRunID, WorkflowId: voice.WorkflowId, EntryBlockId: "voice.start"}
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, transferStart, nil, 200)
	call("DELETE", "/api/workflow-validator/workflow?workflowId="+voice.WorkflowId, nil, nil, 200)
	call("GET", voicePath, nil, nil, 404)
	if _, err := db.Exec(ctx, "UPDATE owners.owners SET removed=true WHERE id=$1", otherOwnerID); err != nil {
		t.Fatal(err)
	}
	request(t, validatorServer.URL, "GET", listPath, otherOwnerID, nil, nil, 401)
	if _, err := db.Exec(ctx, "UPDATE owners.owners SET removed=false WHERE id=$1", otherOwnerID); err != nil {
		t.Fatal(err)
	}
	validatorServer.Close()
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, runapi.StartWorkflowRunRequest{
		RunId: uuid.NewString(), WorkflowId: voice.WorkflowId, EntryBlockId: "voice.start",
	}, nil, 404)
	request(t, engine.URL, "GET", runPath, ownerID, nil, &state, 200)
	if state.Status != "completed" {
		t.Fatalf("deleting definition changed existing run: %+v", state)
	}

	var offlineRun runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow-engine/run", ownerID, runapi.StartWorkflowRunRequest{
		RunId: offlineRunID, WorkflowId: payment.WorkflowId, EntryBlockId: "start",
	}, &offlineRun, 200)
	if offlineRun.Status != "waiting_payment" {
		t.Fatalf("run did not start with the validator offline: %+v", offlineRun)
	}

	transferPath := "/api/workflow-engine/run/" + transferRunID
	request(t, engine.URL, "GET", transferPath, otherOwnerID, nil, nil, 404)
	if _, err := db.Exec(ctx, "UPDATE owners.services SET owner_id = $1 WHERE id = $2", otherOwnerID, serviceID); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Exec(context.Background(), "UPDATE owners.services SET owner_id = $1, removed = false WHERE id = $2", ownerID, serviceID); err != nil {
			t.Error(err)
		}
	}()
	answer := runapi.WorkflowTextEvent{EventId: uuid.NewString(), Text: "После передачи сервиса"}
	request(t, engine.URL, "GET", transferPath, ownerID, nil, nil, 404)
	request(t, engine.URL, "POST", transferPath+"/events", ownerID, answer, nil, 404)
	request(t, engine.URL, "POST", "/api/workflow-engine/run", otherOwnerID, transferStart, &state, 200)
	if state.Status != "waiting_message" {
		t.Fatalf("transfer changed the pending run: %+v", state)
	}
	request(t, engine.URL, "POST", transferPath+"/events", otherOwnerID, answer, &state, 200)
	if state.Status != "completed" {
		t.Fatalf("new service owner could not resume the saved graph: %+v", state)
	}
	if _, err := db.Exec(ctx, "UPDATE owners.services SET removed = true WHERE id = $1", serviceID); err != nil {
		t.Fatal(err)
	}
	request(t, engine.URL, "GET", transferPath, otherOwnerID, nil, nil, 404)
	if _, err := db.Exec(ctx, "UPDATE owners.owners SET removed=true WHERE id=$1", ownerID); err != nil {
		t.Fatal(err)
	}
	request(t, engine.URL, "GET", transferPath, ownerID, nil, nil, 401)
}

func repoPath(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", ".."}, parts...)...)
}

func startExecutor(t *testing.T, dsn string) *httptest.Server {
	t.Helper()
	db, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(executor.NewServer(db, nil))
	t.Cleanup(func() {
		httpServer.Close()
		db.Close()
	})
	return httpServer
}

func seedOwner(t *testing.T, ctx context.Context, db *pgxpool.Pool) (string, string, string, string) {
	t.Helper()
	create := func() (string, string) {
		owner, service := uuid.NewString(), uuid.NewString()
		if _, err := db.Exec(ctx, `
			INSERT INTO owners.owners (id, first_name, last_name, email)
			VALUES ($1, 'Integration', 'Test', $2)`, owner, owner+"@example.invalid"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			for _, query := range []string{
				"DELETE FROM workflow_validator.workflows WHERE service_id = $1",
				"DELETE FROM owners.services WHERE id = $1",
			} {
				if _, err := db.Exec(context.Background(), query, service); err != nil {
					t.Error(err)
				}
			}
			if _, err := db.Exec(context.Background(), "DELETE FROM owners.owners WHERE id = $1", owner); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.Exec(ctx, "INSERT INTO owners.services (id, owner_id, name) VALUES ($1, $2, 'Workflow test')", service, owner); err != nil {
			t.Fatal(err)
		}
		return owner, service
	}
	owner, service := create()
	otherOwner, otherService := create()
	return owner, service, otherOwner, otherService
}

func graphBatch(blocks ...validatorapi.WorkflowBlockDto) validatorapi.UpsertWorkflowBlocksRequest {
	return validatorapi.UpsertWorkflowBlocksRequest{Blocks: blocks}
}

func block(id, kind, metadata string) validatorapi.WorkflowBlockDto {
	return validatorapi.WorkflowBlockDto{Id: id, Type: kind, Metadata: metadata}
}

type persistedRun struct {
	Input    map[string]any
	State    map[string]any
	Results  map[string]map[string]any
	Messages []struct {
		Text          string
		DialogsStatus string
	}
}

type workflowClient struct {
	signingKey ed25519.PrivateKey
}

func newWorkflowClient(t *testing.T) workflowClient {
	t.Helper()
	publicKey, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_PUBLIC_KEY", base64.StdEncoding.EncodeToString(publicKey))
	t.Setenv("AUTH_COOKIE_NAME", "s1_token")
	return workflowClient{signingKey: key}
}

func (c workflowClient) request(t *testing.T, base, method, path, userID string, body, result any, status int) {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Error(err)
			return
		}
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(payload))
	if err != nil {
		t.Error(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/api/workflow-engine/payments/") {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN"))
	}
	if userID != "" {
		claims := jwt.MapClaims{"sub": userID, "exp": time.Now().Add(time.Hour).Unix()}
		value, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(c.signingKey)
		if err != nil {
			t.Error(err)
			return
		}
		req.AddCookie(&http.Cookie{Name: "s1_token", Value: value})
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Error(err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		data, _ := io.ReadAll(resp.Body)
		t.Errorf("%s %s: got %d, want %d: %s", method, path, resp.StatusCode, status, data)
		return
	}
	if result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			t.Error(err)
		}
	}
}
