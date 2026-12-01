package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	validatorapi "s1_workflow_validator_api/models"
	"system1/scenario/internal/validator"
)

func TestPublishWorkflowGraph(t *testing.T) {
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
	ownerID, serviceID, otherOwnerID, otherServiceID := seedOwner(t, ctx, db)
	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	handler := validator.NewServer(db, catalog)
	server := httptest.NewServer(handler)
	defer server.Close()
	workflowID := uuid.NewString()
	path := "/v1/workflow/" + workflowID
	graph := validatorapi.PublishWorkflowGraphRequest{ServiceId: serviceID, Blocks: []validatorapi.WorkflowBlockDto{
		block("entry", "wait_message", `{"next":"reply"}`),
		block("reply", "send_message", `{"text":"Hello"}`),
	}}

	broken := graph
	broken.Blocks = graph.Blocks[:1]
	request(t, server.URL, "PUT", path+"/graph", ownerID, broken, nil, 422)
	request(t, server.URL, "GET", path, ownerID, nil, nil, 404)
	var result validatorapi.WorkflowDto
	for range 2 {
		request(t, server.URL, "PUT", path+"/graph", ownerID, graph, &result, 200)
		if result.WorkflowId != workflowID || result.ServiceId != serviceID {
			t.Fatalf("unexpected publication: %+v", result)
		}
	}
	request(t, server.URL, "PUT", path+"/graph", ownerID, broken, nil, 422)
	foreign := graph
	foreign.ServiceId = otherServiceID
	request(t, server.URL, "PUT", path+"/graph", otherOwnerID, foreign, nil, 404)
	request(t, server.URL, "PUT", path+"/graph", ownerID, foreign, nil, 404)
	if _, err := db.Exec(ctx, "UPDATE owners.services SET owner_id=$1 WHERE id=$2", ownerID, otherServiceID); err != nil {
		t.Fatal(err)
	}
	request(t, server.URL, "PUT", path+"/graph", ownerID, foreign, nil, 409)

	var list validatorapi.WorkflowBlockListDto
	request(t, server.URL, "GET", path+"/block/list", ownerID, nil, &list, 200)
	if len(list.Blocks) != 2 || decodeObject(t, list.Blocks[0].Metadata)["next"] != "reply" || decodeObject(t, list.Blocks[1].Metadata)["text"] != "Hello" {
		t.Fatalf("unsuccessful publication changed the graph: %+v", list)
	}
	graph.Blocks = []validatorapi.WorkflowBlockDto{block("counter", "set_value", `{"ref":"state.counter","value":9007199254740993}`)}
	request(t, server.URL, "PUT", path+"/graph", ownerID, graph, nil, 200)
	request(t, server.URL, "GET", path+"/block?blockId=reply", ownerID, nil, nil, 404)
	var raw validatorapi.WorkflowBlockDto
	request(t, server.URL, "GET", path+"/block?blockId=counter", ownerID, nil, &raw, 200)
	var params map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw.Metadata), &params); err != nil {
		t.Fatal(err)
	}
	if got := string(params["value"]); got != "9007199254740993" {
		t.Fatalf("number changed during publication: %s", got)
	}
	// Two publications for the same service must not both claim the same command.
	entryGraph := validatorapi.PublishWorkflowGraphRequest{ServiceId: serviceID, Blocks: []validatorapi.WorkflowBlockDto{
		block("entry", "command", `{"scope":"entry","command":"/start","next":"reply"}`),
		block("reply", "send_message", `{"text":"hello"}`),
	}}
	data, err := json.Marshal(entryGraph)
	if err != nil {
		t.Fatal(err)
	}
	statuses := make(chan int, 2)
	for range 2 {
		go func() {
			path := "/v1/workflow/" + uuid.NewString() + "/graph?userId=" + ownerID
			req := httptest.NewRequest("PUT", path, bytes.NewReader(data))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			statuses <- rec.Code
		}()
	}
	got := []int{<-statuses, <-statuses}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 422}) {
		t.Fatalf("concurrent entry command claims returned %v", got)
	}

	// Moving a graph and editing individual blocks must use the same service-wide check.
	entryGraph.ServiceId = otherServiceID
	otherPath := "/v1/workflow/" + uuid.NewString()
	request(t, server.URL, "PUT", otherPath+"/graph", ownerID, entryGraph, nil, 200)
	request(t, server.URL, "PUT", otherPath, ownerID, map[string]string{"serviceId": serviceID}, nil, 422)
	request(t, server.URL, "GET", otherPath, ownerID, nil, &result, 200)
	if result.ServiceId != otherServiceID {
		t.Fatal("rejected move changed the service")
	}
	request(t, server.URL, "POST", path+"/bulk/block", ownerID, graphBatch(
		block("another", "command", `{"scope":"entry","command":"/start","next":"counter"}`),
	), nil, 422)
	request(t, server.URL, "GET", path+"/block?blockId=another", ownerID, nil, nil, 404)

	wait := block("wait", "wait_message", `{"scope":"entry","saveAs":"text","next":"counter"}`)
	request(t, server.URL, "POST", path+"/bulk/block", ownerID, graphBatch(wait), nil, 204)
	wait.Id = "wait2"
	request(t, server.URL, "POST", path+"/bulk/block", ownerID, graphBatch(wait), nil, 422)
	wait.Metadata = `{"scope":"run","saveAs":"text","next":"counter"}`
	request(t, server.URL, "POST", path+"/bulk/block", ownerID, graphBatch(wait), nil, 204)
}
