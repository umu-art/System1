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
	runapi "s1_workflow_engine_api/models"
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
	ownerID, serviceID, otherOwner, otherService := seedOwner(t, ctx, db)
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
	var droppedSend, droppedProcessed, allowRetry atomic.Bool
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.Method == http.MethodPost && response.Request.URL.Path == "/api/dialogs/message" &&
			response.StatusCode == http.StatusCreated && (!droppedSend.Swap(true) || !allowRetry.Load()) {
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

	engineDB := db
	if engineDSN := os.Getenv("TEST_ENGINE_DATABASE_URL"); engineDSN != "" {
		engineDB, err = pgxpool.New(ctx, engineDSN)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(engineDB.Close)
	}
	messaging, err := executor.NewMessaging(engineDB, dialogs.URL, rabbitURL)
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
	engine := httptest.NewServer(executor.NewServer(engineDB, "test", messaging))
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
		block("reply2", "send_message", `{"text":"Подтвердите","next":"confirm"}`),
		block("confirm", "command", `{"command":"/start","scope":"run","next":"done"}`),
		block("done", "send_message", `{"text":"Готово"}`),
		block("welcome", "wait_message", `{"scope":"entry","saveAs":"greeting","next":"greet"}`),
		block("greet", "send_message", `{"text":"Принято"}`),
		block("other", "wait_message", `{"priority":1,"next":"reply2"}`),
	), nil, 204)

	var foreignWorkflow validatorapi.WorkflowDto
	request(t, editor.URL, "POST", "/v1/workflow", otherOwner, map[string]string{"serviceId": otherService}, &foreignWorkflow, 201)
	request(t, editor.URL, "POST", "/v1/workflow/"+foreignWorkflow.WorkflowId+"/bulk/block", otherOwner, graphBatch(
		block("start", "command", `{"command":"/start","scope":"entry","next":"reply"}`),
		block("reply", "send_message", `{"text":"Чужой сервис"}`),
	), nil, 204)

	defer func() {
		if _, err := db.Exec(context.Background(), "DELETE FROM workflow.runs WHERE dialog_id = $1", dialogID); err != nil {
			t.Error(err)
		}
	}()
	otherRunID := uuid.NewString()
	start := runapi.StartWorkflowRunRequest{
		RunId: otherRunID, WorkflowId: workflow.WorkflowId, EntryBlockId: "other", DialogId: dialogID, ClientId: clientID,
	}
	stranger := start
	stranger.ClientId = uuid.NewString()
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, stranger, nil, 404)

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
	greetingID := postInbound("Свободный текст")
	greetingReply := expectReply("Принято")
	var greeting runapi.WorkflowRunDto
	request(t, engine.URL, "GET", "/api/workflow/messages/"+greetingID+"/run", ownerID, nil, &greeting, 200)
	if len(greeting.Messages) != 1 || greeting.Messages[0].DialogsStatus != runapi.PENDING {
		t.Fatalf("the engine reported the reply as confirmed before receiving HTTP 201: %+v", greeting.Messages)
	}
	allowRetry.Store(true)
	if greeting.Status != "completed" || greeting.Input["greeting"] != "Свободный текст" {
		t.Fatalf("free text did not execute its registered entry: %+v", greeting)
	}
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, start, nil, 200)
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, start, nil, 200)
	entryMessage := postInbound("/start")
	firstReply := expectReply("Начинаем")
	lookup := "/api/workflow/messages/" + entryMessage + "/run"
	request(t, engine.URL, "GET", lookup, otherOwner, nil, nil, 404)
	var initial runapi.WorkflowRunDto
	request(t, engine.URL, "GET", lookup, ownerID, nil, &initial, 200)
	if initial.WorkflowId != workflow.WorkflowId || initial.Status != "waiting_message" || initial.BlockId != "wait1" {
		t.Fatalf("entry command did not start the service workflow: %+v", initial)
	}
	runID := initial.RunId
	repeated := postInbound("/start")
	reminderReply := expectReply("Сценарий уже запущен и ожидает сообщение.")
	first := postInbound("Первое сообщение")
	secondReply := expectReply("Продолжим")
	second := postInbound("Второе сообщение")
	questionReply := expectReply("Подтвердите")
	confirmation := postInbound("/start")
	thirdReply := expectReply("Готово")
	incomingIDs := []string{entryMessage, repeated, first, second, confirmation}

	for {
		var processed, pending int
		err := db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM dialogs.messages WHERE id = ANY($1::uuid[]) AND processing_status = 'processed'),
			(SELECT count(*) FROM workflow.outbound_messages WHERE run_id = $2)`, incomingIDs, runID).Scan(&processed, &pending)
		if err != nil {
			t.Fatalf("wait for processing and visible replies: %v", err)
		}
		if processed == len(incomingIDs) && pending == 0 {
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
		state.Input["second"] != "Второе сообщение" || len(state.Messages) != 5 {
		t.Fatalf("unexpected run after messages: %+v", state)
	}
	for _, reply := range state.Messages {
		if reply.DialogsStatus != runapi.ACCEPTED {
			t.Fatalf("dialog reply %q has status %q", reply.Text, reply.DialogsStatus)
		}
	}
	waitForStatus := func(runID string, want runapi.WorkflowDialogsStatus) {
		t.Helper()
		for {
			var run runapi.WorkflowRunDto
			request(t, engine.URL, "GET", "/api/workflow/runs/"+runID, ownerID, nil, &run, 200)
			if len(run.Messages) == 1 && run.Messages[0].DialogsStatus == want {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("reply status did not become %q: %+v", want, run.Messages)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	waitForStatus(greeting.RunId, runapi.ACCEPTED)
	for _, msgID := range incomingIDs {
		var linked runapi.WorkflowRunDto
		request(t, engine.URL, "GET", "/api/workflow/messages/"+msgID+"/run", ownerID, nil, &linked, 200)
		if linked.RunId != runID || linked.Status != "completed" {
			t.Fatalf("message %s linked to unexpected run: %+v", msgID, linked)
		}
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
	expected := []string{greetingReply, firstReply, reminderReply, secondReply, questionReply, thirdReply}
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("unexpected saved replies: got %v, want %v", actual, expected)
	}
	select {
	case duplicate := <-replies:
		t.Fatalf("unexpected extra outbound notification with delivery tag %d", duplicate.DeliveryTag)
	case <-time.After(300 * time.Millisecond):
	}
	rejected := start
	rejected.RunId, rejected.EntryBlockId = uuid.NewString(), "start"
	// Occupy this reply's stable ID with another text to get a real HTTP 409 from s1-dialogs.
	conflictingID := uuid.NewSHA1(uuid.MustParse(rejected.RunId), []byte("s1-workflow:outbound:1")).String()
	request(t, dialogsURL, "POST", "/api/dialogs/message", "", dialogsapi.CreateMessageRequest{
		DialogId: dialogID, MessageId: conflictingID, Direction: dialogsapi.MESSAGEDIRECTION_OUTBOUND,
		Text: "Ранее сохранённое сообщение",
	}, nil, 201)
	expectReply("Ранее сохранённое сообщение")
	var pending runapi.WorkflowRunDto
	request(t, engine.URL, "POST", "/api/workflow/runs", ownerID, rejected, &pending, 200)
	if len(pending.Messages) != 1 || pending.Messages[0].DialogsStatus != runapi.PENDING {
		t.Fatalf("new dialog reply was not queued: %+v", pending.Messages)
	}
	waitForStatus(rejected.RunId, runapi.REJECTED)
	request(t, engine.URL, "GET", "/api/workflow/runs/"+rejected.RunId, otherOwner, nil, nil, 404)
	t.Run("out of order notifications", func(t *testing.T) {
		otherDialog, otherClient := seedDialog(t, ctx, db, otherService)
		older, newer := uuid.NewString(), uuid.NewString()
		_, err := db.Exec(ctx, `INSERT INTO dialogs.messages
			(id, dialog_id, client_id, direction, text, processing_status, created) VALUES
			($1, $3, $4, 'inbound', 'first', 'pending', now() - interval '1 second'),
			($2, $3, $4, 'inbound', 'second', 'pending', now())`, older, newer, otherDialog, otherClient)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.Exec(context.Background(), "DELETE FROM workflow.inbound_messages WHERE id IN ($1, $2)", older, newer); err != nil {
				t.Error(err)
			}
		})
		for _, id := range []string{newer, older} {
			payload, err := json.Marshal(dialogsapi.MessageRequest{MessageId: id})
			if err != nil {
				t.Fatal(err)
			}
			if err := channel.PublishWithContext(ctx, "", "s1.dialogs.inbound", false, false, amqp.Publishing{
				ContentType: "application/json", Body: payload,
			}); err != nil {
				t.Fatal(err)
			}
		}
		for {
			var count int
			err := db.QueryRow(ctx, `SELECT count(*) FROM dialogs.messages
				WHERE id IN ($1, $2) AND processing_status = 'processed'`, older, newer).Scan(&count)
			if err != nil {
				t.Fatalf("out-of-order notifications blocked the queue: %v", err)
			}
			if count == 2 {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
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
