package integration

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	runapi "s1_workflow_engine_api/models"
	validatorapi "s1_workflow_validator_api/models"
	"system1/scenario/internal/validator"
)

func TestWorkflowPersistentWaitAndConcurrentPayments(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL must point to a migrated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ownerID, serviceID, _, _ := seedOwner(t, ctx, db)
	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	editor := httptest.NewServer(validator.NewServer(db, catalog))
	defer editor.Close()
	var workflow validatorapi.WorkflowDto
	request(t, editor.URL, "POST", "/v1/workflow", ownerID, map[string]string{"serviceId": serviceID}, &workflow, 201)
	request(t, editor.URL, "POST", "/v1/workflow/"+workflow.WorkflowId+"/bulk/block", ownerID, graphBatch(
		block("collect", "wait_message", `{"resetAfterReceive":false,"next":"payment"}`),
		block("payment", "wait_payment", `{"paymentId":{"ref":"event.text"},"onSucceeded":"success","onCanceled":"cancel"}`),
		block("success", "send_message", `{"text":"Оплачено"}`),
		block("cancel", "send_message", `{"text":"Отменено"}`),
	), nil, 204)

	engine := startExecutor(t, dsn)
	runID := uuid.NewString()
	defer func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM workflow.runs WHERE id = $1", runID); err != nil {
			t.Error(err)
		}
	}()
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, runapi.StartWorkflowRunRequest{
		RunId: runID, WorkflowId: workflow.WorkflowId, EntryBlockId: "collect",
	}, nil, 200)
	// В старых запусках точка ожидания хранится только в current_block_id.
	if _, err := db.Exec(ctx, "UPDATE workflow.runs SET state = state - 'waits' WHERE id = $1", runID); err != nil {
		t.Fatal(err)
	}
	events := "/api/workflow/runs/" + runID + "/events"
	for _, payment := range []string{"invoice-1", "invoice-2"} {
		var state runapi.WorkflowRunDto
		request(t, engine.URL, "POST", events, ownerID, runapi.WorkflowRunEventRequest{
			EventId: uuid.NewString(), Text: payment,
		}, &state, 200)
		if state.Status != "waiting_payment" || state.BlockId != "payment" {
			t.Fatalf("expected payment for %s: %+v", payment, state)
		}
	}
	engine.Close()
	engine = startExecutor(t, dsn)
	second := runapi.WorkflowRunEventRequest{EventId: uuid.NewString(), PaymentId: "invoice-2", PaymentStatus: "succeeded"}
	for range 2 {
		var state runapi.WorkflowRunDto
		request(t, engine.URL, "POST", events, ownerID, second, &state, 200)
		if state.Status != "waiting_payment" || len(state.Messages) != 1 || state.Messages[0].Text != "Оплачено" {
			t.Fatalf("first invoice or reply lost on retry: %+v", state)
		}
	}
	var state runapi.WorkflowRunDto
	request(t, engine.URL, "POST", events, ownerID, runapi.WorkflowRunEventRequest{
		EventId: uuid.NewString(), PaymentId: "invoice-1", PaymentStatus: "canceled",
	}, &state, 200)
	if state.Status != "completed" || len(state.Messages) != 2 || state.Messages[1].Text != "Отменено" {
		t.Fatalf("persistent wait outlived its run or payment was lost: %+v", state)
	}
}
