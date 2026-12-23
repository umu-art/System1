package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dialogsapi "s1_dialogs_api/models"
	"system1/scenario/internal/testsession"
	"system1/scenario/internal/validator"
)

func TestDialogVariablesAcrossWorkflowRuns(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	owner, service, dialog, otherDialog := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	fixtures := []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO owners.owners (id, first_name, last_name, email) VALUES ($1,'Dialog','Fixture',$2)", []any{owner, owner + "@example.invalid"}},
		{"INSERT INTO owners.services (id, owner_id, name) VALUES ($1,$2,'Dialog fixture')", []any{service, owner}},
		{"INSERT INTO dialogs.dialogs (id, service_id, type) VALUES ($1,$3,'private'),($2,$3,'private')", []any{dialog, otherDialog, service}},
	}
	defer func() {
		for _, stmt := range []struct{ sql, arg string }{
			{"DELETE FROM workflow.runs WHERE service_id=$1", service},
			{"DELETE FROM workflow_validator.workflows WHERE service_id=$1", service},
			{"DELETE FROM workflow.dialog_variables WHERE service_id=$1", service},
			{"DELETE FROM dialogs.dialogs WHERE service_id=$1", service},
			{"DELETE FROM owners.owners WHERE id=$1", owner},
		} {
			if _, err := db.Exec(context.Background(), stmt.sql, stmt.arg); err != nil {
				t.Error(err)
			}
		}
	}()
	for _, fixture := range fixtures {
		if _, err := db.Exec(ctx, fixture.sql, fixture.args...); err != nil {
			t.Fatal(err)
		}
	}

	catalog, err := validator.LoadCatalog(filepath.Join("..", "..", "..", "..", "api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	testsession.Configure(t)
	handler := validator.NewServer(db, catalog)
	publish := func(blocks []map[string]string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"serviceId": service, "blocks": blocks})
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/workflow-validator/workflow/" + uuid.NewString() + "/graph"
		req := httptest.NewRequest(http.MethodPut, path, bytes.NewReader(body))
		req.AddCookie(testsession.Cookie(t, owner))
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("publish: HTTP %d: %s", res.Code, res.Body)
		}
	}
	publish([]map[string]string{
		{"id": "entry", "type": "command", "metadata": `{"command":"/grant","scope":"entry","next":"grant"}`},
		{"id": "grant", "type": "set_value", "metadata": `{"ref":"dialog.remaining_attempts","value":3,"next":"mark"}`},
		{"id": "mark", "type": "set", "metadata": `{"assign":[{"var":"dialog.generating","op":"set","value":true},{"var":"state.run_only","op":"set","value":17}]}`},
	})
	publish([]map[string]string{
		{"id": "entry", "type": "command", "metadata": `{"command":"/use","scope":"entry","next":"check"}`},
		{"id": "check", "type": "condition", "metadata": `{"cases":[{"expr":"has(dialog.generating) && dialog.generating && !has(state.run_only)","next":"consume"}],"default":"empty"}`},
		{"id": "consume", "type": "add_value", "metadata": `{"ref":"dialog.remaining_attempts","value":-1,"next":"label"}`},
		{"id": "label", "type": "set", "metadata": `{"assign":[{"var":"dialog.generating","op":"set","value":false},{"var":"dialog.message","op":"set","value":"'Remaining: ' + string(dialog.remaining_attempts)"}],"next":"reply"}`},
		{"id": "reply", "type": "send_message", "metadata": `{"text":{"ref":"dialog.message"}}`},
		{"id": "empty", "type": "send_message", "metadata": `{"text":"No active generation"}`},
	})

	client := uuid.NewString()
	runCommand := func(where, command string) *run {
		t.Helper()
		var current *run
		err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			var err error
			current, err = routeMessage(ctx, tx, dialogsapi.MessageDto{DialogId: where, ClientId: client, Text: command}, service, uuid.NewString())
			return err
		})
		if err != nil || current == nil || current.Status != completed {
			t.Fatalf("run %s: %v, %#v", command, err, current)
		}
		return current
	}
	writeRun := runCommand(dialog, "/grant")
	readRun := runCommand(dialog, "/use")
	if writeRun.ID == readRun.ID || writeRun.WorkflowID == readRun.WorkflowID || len(readRun.Data.Messages) != 1 ||
		readRun.Data.Messages[0].Text != "Remaining: 2" {
		t.Fatalf("second workflow did not read and update state: %#v", readRun.Data.Messages)
	}
	isolated := runCommand(otherDialog, "/use")
	if len(isolated.Data.Messages) != 1 || isolated.Data.Messages[0].Text != "No active generation" {
		t.Fatalf("the other dialog saw the variable: %#v", isolated.Data.Messages)
	}
	var variables map[string]any
	if err := db.QueryRow(ctx, "SELECT variables FROM workflow.dialog_variables WHERE service_id=$1 AND dialog_id=$2", service, dialog).Scan(&variables); err != nil {
		t.Fatal(err)
	}
	if variables["remaining_attempts"] != float64(2) || variables["generating"] != false || variables["run_only"] != nil {
		t.Fatalf("unexpected saved dialog state: %#v", variables)
	}
}
