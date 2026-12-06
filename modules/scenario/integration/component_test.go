package integration

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	runapi "s1_workflow_engine_api/models"
	validatorapi "s1_workflow_validator_api/models"
	"system1/scenario/internal/validator"
)

func TestNestedComponentPublicationAndResume(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	owner, service, _, _ := seedOwner(t, ctx, db)
	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(validator.NewServer(db, catalog))
	t.Cleanup(server.Close)
	data, err := os.ReadFile(repoPath("docs", "workflow", "support.component.json"))
	if err != nil {
		t.Fatal(err)
	}
	var example []struct {
		ID, Type string
		Metadata json.RawMessage
	}
	if err := json.Unmarshal(data, &example); err != nil {
		t.Fatal(err)
	}
	var blocks []validatorapi.WorkflowBlockDto
	for _, n := range example {
		blocks = append(blocks, block(n.ID, n.Type, string(n.Metadata)))
	}
	workflow, run := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		if _, err := db.Exec(ctx, "DELETE FROM workflow.runs WHERE id=$1", run); err != nil {
			t.Error(err)
		}
	})
	publish := func() {
		request(t, server.URL, "PUT", "/api/workflow-validator/workflow/"+workflow+"/graph", owner, map[string]any{"serviceId": service, "blocks": blocks}, nil, 200)
	}
	publish()
	var manifest validatorapi.WorkflowManifestDto
	request(t, server.URL, "GET", "/api/workflow-validator/workflow/block/manifest?serviceId="+service, owner, nil, &manifest, 200)
	if len(manifest.Components) != 2 {
		t.Fatalf("missing published versions: %d", len(manifest.Components))
	}
	var instance map[string]any
	if err := json.Unmarshal([]byte(blocks[1].Metadata), &instance); err != nil {
		t.Fatal(err)
	}
	d := instance["definition"].(map[string]any)
	child := d["blocks"].([]any)[0].(map[string]any)["metadata"].(map[string]any)
	delete(child, "definition")
	child["version"] = 1
	portable, err := json.Marshal(instance)
	if err != nil {
		t.Fatal(err)
	}
	blocks[1].Metadata = string(portable)
	publish()
	blocks[1].Metadata = `{"version":1,"settings":{"question":"Что произошло с заказом?"},"on":{"submitted":"save"}}`
	publish()
	engine := startExecutor(t, dsn)
	var state runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow-engine/run", owner, runapi.StartWorkflowRunRequest{RunId: run, WorkflowId: workflow, EntryBlockId: "start"}, &state, 200)
	if state.BlockId != "intake/ask_issue/reply" || state.Status != "waiting_message" {
		t.Fatalf("waiting: %+v", state)
	}
	engine.Close()
	blocks[len(blocks)-1].Metadata = `{"text":"Changed after publication"}`
	publish()
	engine = startExecutor(t, dsn)
	t.Cleanup(engine.Close)
	event := runapi.WorkflowRunEventRequest{EventId: uuid.NewString(), Text: "Двойное списание"}
	for i := 0; i < 2; i++ {
		request(t, engine.URL, "POST", "/api/workflow-engine/run/"+run+"/events", owner, event, &state, 200)
	}
	if state.Status != "completed" {
		t.Fatalf("completed: %+v", state)
	}
	var issue string
	var msgs []struct{ Text string }
	if err := db.QueryRow(ctx, "SELECT variables->'state'->>'issue',state->'messages' FROM workflow.runs WHERE id=$1", run).Scan(&issue, &msgs); err != nil {
		t.Fatal(err)
	}
	if issue != event.Text || len(msgs) != 2 || msgs[0].Text != "Что произошло с заказом?" || msgs[1].Text != "Передача в поддержку пока недоступна." {
		t.Fatalf("%s: %+v", issue, msgs)
	}
}

func TestPresetReferenceAndRunSnapshot(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	owner, service, _, _ := seedOwner(t, ctx, db)
	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(validator.NewServer(db, catalog))
	t.Cleanup(server.Close)
	name := "question_" + uuid.NewString()
	def := map[string]any{"name": name, "version": 1, "title": "Вопрос", "entry": "reply", "description": "Ответ клиента", "ports": []string{"answered"},
		"blocks":  []any{map[string]any{"id": "reply", "type": "wait_message", "metadata": map[string]any{"next": "@answered"}}},
		"outputs": map[string]any{"answer": map[string]string{"type": "string", "from": "steps.reply.result.text"}}}
	if _, err = db.Exec(ctx, "INSERT INTO workflow_validator.preset_versions VALUES($1,1,$2)", name, def); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := db.Exec(ctx, "DELETE FROM workflow_validator.preset_versions WHERE preset_type=$1", name)
		if err != nil {
			t.Error(err)
		}
	})
	wf, run := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_, err := db.Exec(ctx, "DELETE FROM workflow.runs WHERE id=$1", run)
		if err != nil {
			t.Error(err)
		}
	})
	ref := map[string]any{"presetType": name, "version": 1, "on": map[string]string{"answered": "done"}}
	raw, _ := json.Marshal(ref)
	blocks := []validatorapi.WorkflowBlockDto{block("start", "command", `{"command":"/preset","scope":"entry","next":"question"}`), block("question", "preset", string(raw)), block("done", "send_message", `{"text":"{{ steps.question.result.answer }}"}`)}
	publish := func(status int) {
		request(t, server.URL, "PUT", "/api/workflow-validator/workflow/"+wf+"/graph", owner, map[string]any{"serviceId": service, "blocks": blocks}, nil, status)
	}
	publish(200)
	var stored map[string]any
	if err := db.QueryRow(ctx, "SELECT metadata FROM workflow_validator.blocks WHERE workflow_id=$1 AND id='question'", wf).Scan(&stored); err != nil || stored["definition"] != nil || stored["presetType"] != name {
		t.Fatalf("stored preset: %v, %v", stored, err)
	}
	engine := startExecutor(t, dsn)
	var state runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow-engine/run", owner, runapi.StartWorkflowRunRequest{RunId: run, WorkflowId: wf, EntryBlockId: "start"}, &state, 200)
	if state.Status != "waiting_message" || state.BlockId != "question/reply" {
		t.Fatalf("wait: %+v", state)
	}
	engine.Close()
	ref["version"] = 2
	raw, _ = json.Marshal(ref)
	blocks[1].Metadata = string(raw)
	publish(422)
	blocks = []validatorapi.WorkflowBlockDto{block("start", "command", `{"command":"/other","scope":"entry","next":"done"}`), block("done", "send_message", `{"text":"Новый граф"}`)}
	publish(200)
	next := startExecutor(t, dsn)
	event := runapi.WorkflowRunEventRequest{EventId: uuid.NewString(), Text: "Привет"}
	for i := 0; i < 2; i++ {
		state = runapi.WorkflowRunDto{}
		request(t, next.URL, "POST", "/api/workflow-engine/run/"+run+"/events", owner, event, &state, 200)
		if state.Status != "completed" {
			t.Fatalf("resume: %+v", state)
		}
	}
	var answer string
	if err := db.QueryRow(ctx, "SELECT state->'results'->'question'->>'answer' FROM workflow.runs WHERE id=$1", run).Scan(&answer); err != nil || answer != event.Text {
		t.Fatalf("stored answer: %q, %v", answer, err)
	}

}
