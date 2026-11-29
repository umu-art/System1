package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	dialogsapi "s1_dialogs_api/models"
	runapi "s1_workflow_api/models"
	validatorapi "s1_workflow_validator_api/models"

	"system1/scenario/internal/executor"
	"system1/scenario/internal/validator"
)

func TestWorkflowDialogMessages(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	dialogsURL := os.Getenv("TEST_DIALOGS_URL")
	rabbitURL := os.Getenv("TEST_RABBITMQ_URL")
	if dsn == "" || dialogsURL == "" || rabbitURL == "" {
		t.Skip("Set TEST_DATABASE_URL, TEST_DIALOGS_URL and TEST_RABBITMQ_URL for an isolated environment")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	ownerID, serviceID, _, _ := seedOwner(t, ctx, db)
	dialogID, clientID := seedDialog(t, ctx, db, serviceID)

	connection, err := amqp.Dial(rabbitURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.CloseDeadline(time.Now().Add(5 * time.Second)) }()
	channel, err := connection.Channel()
	if err != nil {
		t.Fatal(err)
	}
	for _, queue := range []string{"s1.dialogs.inbound", "s1.dialogs.outbound"} {
		if _, err := channel.QueueDeclare(queue, true, false, false, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	replies, err := channel.Consume("s1.dialogs.outbound", "", false, false, false, false, nil)
	if err != nil {
		t.Fatal(err)
	}

	upstream, err := url.Parse(dialogsURL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	var droppedSend, droppedProcessed atomic.Bool
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.Method == http.MethodPost && response.Request.URL.Path == "/api/dialogs/message" &&
			response.StatusCode == http.StatusCreated && droppedSend.CompareAndSwap(false, true) {
			response.StatusCode = http.StatusBadGateway
			response.Status = "502 Bad Gateway"
		}
		return nil
	}
	dialogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/dialogs/message/processed" && droppedProcessed.CompareAndSwap(false, true) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer dialogs.Close()

	messaging, err := executor.NewMessaging(db, dialogs.URL, rabbitURL)
	if err != nil {
		t.Fatal(err)
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan error, 1)
	go func() { workerDone <- messaging.Run(workerCtx) }()
	defer func() {
		stopWorker()
		if err := <-workerDone; err != nil {
			t.Error(err)
		}
	}()
	engine := httptest.NewServer(executor.NewServer(db, "test", messaging))
	defer engine.Close()

	catalog, err := validator.LoadCatalog(repoPath("api", "src", "workflow-blocks.schema.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	editor := httptest.NewServer(validator.NewServer(db, catalog))
	defer editor.Close()
	var workflow validatorapi.WorkflowDto
	request(t, editor.URL, "POST", "/v1/workflow", ownerID, map[string]string{"serviceId": serviceID}, &workflow, 201)
	request(t, editor.URL, "POST", "/v1/workflow/"+workflow.WorkflowId+"/bulk/block", ownerID, graphBatch(
		block("start", "command", `{"command":"/start","scope":"entry","next":"prompt"}`),
		block("prompt", "send_message", `{"text":"Начинаем","next":"wait1"}`),
		block("wait1", "wait_message", `{"priority":10,"saveAs":"first","next":"reply1"}`),
		block("reply1", "send_message", `{"text":"Продолжим","next":"wait2"}`),
		block("wait2", "wait_message", `{"priority":10,"saveAs":"second","next":"reply2"}`),
		block("reply2", "send_message", `{"text":"Готово"}`),
		block("other", "wait_message", `{"priority":1,"next":"reply2"}`),
	), nil, 204)

	runID, otherRunID := uuid.NewString(), uuid.NewString()
	defer func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM workflow.runs WHERE id IN ($1, $2)", runID, otherRunID); err != nil {
			t.Error(err)
		}
	}()
	start := runapi.StartWorkflowRunRequest{
		RunId: runID, WorkflowId: workflow.WorkflowId, EntryBlockId: "start", DialogId: dialogID, ClientId: clientID,
	}
	stranger := start
	stranger.ClientId = uuid.NewString()
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, stranger, nil, 404)
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, start, nil, 200)
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, start, nil, 200)
	other := start
	other.RunId = otherRunID
	other.EntryBlockId = "other"
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, other, nil, 200)

	expectReply := func(wantText string) string {
		t.Helper()
		select {
		case delivery, ok := <-replies:
			if !ok {
				t.Fatal("outbound queue closed")
			}
			var message struct {
				MessageID string `json:"messageId"`
				DialogID  string `json:"dialogId"`
				Text      string `json:"text"`
			}
			if err := json.Unmarshal(delivery.Body, &message); err != nil {
				t.Fatal(err)
			}
			if message.Text != wantText || message.DialogID != dialogID {
				t.Fatalf("unexpected outbound message: %+v", message)
			}
			if _, err := uuid.Parse(message.MessageID); err != nil {
				t.Fatal(err)
			}
			if err := delivery.Ack(false); err != nil {
				t.Fatal(err)
			}
			return message.MessageID
		case <-ctx.Done():
			t.Fatalf("no outbound message for %q: %v", wantText, ctx.Err())
		}
		return ""
	}
	firstReply := expectReply("Начинаем")

	postInbound := func(text string) string {
		t.Helper()
		var incoming dialogsapi.MessageDto
		request(t, dialogsURL, "POST", "/api/dialogs/message", "", dialogsapi.CreateMessageRequest{
			DialogId: dialogID, ClientId: clientID, Direction: dialogsapi.MESSAGEDIRECTION_INBOUND,
			Text: text, ExternalId: uuid.NewString(),
		}, &incoming, 201)
		t.Cleanup(func() {
			if _, err := db.Exec(context.Background(), "DELETE FROM workflow.inbound_messages WHERE id = $1", incoming.Id); err != nil {
				t.Error(err)
			}
		})
		return incoming.Id
	}
	first := postInbound("Первое сообщение")
	secondReply := expectReply("Продолжим")
	second := postInbound("Второе сообщение")
	thirdReply := expectReply("Готово")

	for {
		var processed, pending int
		err := db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM dialogs.messages WHERE id IN ($1, $2) AND processing_status = 'processed'),
			(SELECT count(*) FROM workflow.outbound_messages WHERE run_id = $3)`, first, second, runID).Scan(&processed, &pending)
		if err != nil {
			t.Fatalf("wait for processing and visible replies: %v", err)
		}
		if processed == 2 && pending == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !droppedSend.Load() || !droppedProcessed.Load() {
		t.Fatal("the test did not exercise both retry paths")
	}

	var state runapi.WorkflowRunDto
	request(t, engine.URL, "GET", "/api/workflow/runs/"+runID, ownerID, nil, &state, 200)
	if state.Status != "completed" || state.Input["first"] != "Первое сообщение" ||
		state.Input["second"] != "Второе сообщение" || len(state.Messages) != 3 {
		t.Fatalf("unexpected run after messages: %+v", state)
	}
	var otherState runapi.WorkflowRunDto
	request(t, engine.URL, "GET", "/api/workflow/runs/"+otherRunID, ownerID, nil, &otherState, 200)
	if otherState.Status != "waiting_message" || otherState.BlockId != "other" {
		t.Fatalf("lower priority run received the message: %+v", otherState)
	}
	row, err := db.Query(ctx, `SELECT id::text FROM dialogs.messages
		WHERE dialog_id = $1 AND direction = 'outbound' AND published_at IS NOT NULL ORDER BY id`, dialogID)
	if err != nil {
		t.Fatal(err)
	}
	var actual []string
	for row.Next() {
		var id string
		if err := row.Scan(&id); err != nil {
			row.Close()
			t.Fatal(err)
		}
		actual = append(actual, id)
	}
	if err := row.Err(); err != nil {
		t.Fatal(err)
	}
	expected := []string{firstReply, secondReply, thirdReply}
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("unexpected saved replies: got %v, want %v", actual, expected)
	}
	select {
	case duplicate := <-replies:
		t.Fatalf("unexpected extra outbound notification with delivery tag %d", duplicate.DeliveryTag)
	case <-time.After(300 * time.Millisecond):
	}
}

func seedDialog(t *testing.T, ctx context.Context, db *pgxpool.Pool, serviceID string) (string, string) {
	t.Helper()
	clientID, dialogID := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		for _, statement := range []struct{ query, id string }{
			{"DELETE FROM dialogs.dialogs WHERE id = $1", dialogID},
			{"DELETE FROM dialogs.clients WHERE id = $1", clientID},
		} {
			if _, err := db.Exec(context.Background(), statement.query, statement.id); err != nil {
				t.Error(err)
			}
		}
	})
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO dialogs.clients (id, display_name) VALUES ($1, 'Integration client')", []any{clientID}},
		{"INSERT INTO dialogs.service_clients (service_id, client_id) VALUES ($1, $2)", []any{serviceID, clientID}},
		{"INSERT INTO dialogs.dialogs (id, service_id, type) VALUES ($1, $2, 'private')", []any{dialogID, serviceID}},
		{"INSERT INTO dialogs.dialog_clients (dialog_id, client_id) VALUES ($1, $2)", []any{dialogID, clientID}},
	} {
		if _, err := db.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	return dialogID, clientID
}
