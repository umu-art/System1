package sales

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"s1_sales_api/models"
	engine "s1_workflow_engine_api/models"
	graph "s1_workflow_validator_api/models"
	"system1/scenario/internal/executor"
	"system1/scenario/internal/validator"
)

// Run against a dedicated, migrated database. Only the external provider and the
// identity lookup are substituted. Requests between System1 services use HTTP.
func TestPaymentFlow(t *testing.T) {
	for _, status := range []string{"succeeded", "canceled"} {
		t.Run(status, func(t *testing.T) { testPaymentFlow(t, status, "") })
	}
}

func TestPaymentTiming(t *testing.T) {
	for _, mode := range []string{"instant", "late", "refund", "refund_pending", "refund_canceled", "refund_after_ack", "provider_refund", "polling"} {
		t.Run(mode, func(t *testing.T) { testPaymentFlow(t, "succeeded", mode) })
	}
}

func TestPaymentRouting(t *testing.T) {
	for _, mode := range []string{"trial", "telegram"} {
		t.Run(mode, func(t *testing.T) { testPaymentFlow(t, "succeeded", mode) })
	}
}

func testPaymentFlow(t *testing.T, finalStatus, mode string) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated TEST_DATABASE_URL")
	}
	ctx := context.Background()
	var logs, echoLogs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	owner, service, runID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES($1,'Payment','Test',$2)", owner, owner+"@example.invalid")
	t.Cleanup(func() { exec("DELETE FROM owners.owners WHERE id=$1", owner) })
	otherOwner := uuid.NewString()
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES($1,'Other','Test',$2)", otherOwner, otherOwner+"@example.invalid")
	t.Cleanup(func() { exec("DELETE FROM owners.owners WHERE id=$1", otherOwner) })
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES($1,$2,'Payment test')", service, owner)
	t.Cleanup(func() {
		exec("DELETE FROM sales.refunds WHERE payment_id IN (SELECT id FROM sales.payments WHERE service_id=$1)", service)
		exec("DELETE FROM sales.payments WHERE service_id=$1", service)
		exec("DELETE FROM sales.connections WHERE service_id=$1", service)
		exec("DELETE FROM workflow.runs WHERE service_id=$1", service)
		exec("DELETE FROM workflow_validator.workflows WHERE service_id=$1", service)
		exec("DELETE FROM owners.services WHERE id=$1", service)
	})
	runner := httptest.NewServer(executor.NewServer(db, nil))
	defer runner.Close()
	setOwner := func(id string) { exec("UPDATE owners.services SET owner_id=$1 WHERE id=$2", id, service) }
	owners := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("s1_token")
		if r.URL.Path != "/api/owners/context" || err != nil || cookie.Value != "test-session" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ownerId": owner})
	}))
	defer owners.Close()
	t.Setenv("SALES_WORKER_MAX_ATTEMPTS", "3")
	t.Setenv("SALES_INVOICE_MAX_ATTEMPTS", "3")
	t.Setenv("SALES_INVOICE_RETRY_DELAY", "1ms")
	t.Setenv("SALES_MODE", "test")
	t.Setenv("S1_ENV", "prod")
	if mode == "trial" {
		t.Setenv("SALES_MODE", "live")
	}
	t.Setenv("SALES_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	t.Setenv("SALES_API_TOKEN", strings.Repeat("c", 32))
	t.Setenv("ENGINE_PAYMENT_EVENT_TOKEN", strings.Repeat("e", 32))
	t.Setenv("ENGINE_URL", runner.URL)
	t.Setenv("OWNERS_URL", owners.URL)
	salesDB := db
	if restrictedDSN := os.Getenv("TEST_SALES_DATABASE_URL"); restrictedDSN != "" {
		salesDB, err = pgxpool.New(ctx, restrictedDSN)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(salesDB.Close)
	}
	s, err := New(salesDB)
	if err != nil {
		t.Fatal(err)
	}
	var confirmed, refuseRefund, refundPending, cancelRefund, wrongAmount atomic.Bool
	var providerKey atomic.Value
	var creates, refunds atomic.Int32
	const shop = "123456"
	const key = "test-shop-secret"
	const checkout = "https://example.invalid/checkout"
	const neutral = "https://system1.pro/api/sales/return"
	returnURL := "https://example.invalid/return"
	amount := money{"125.00", "RUB"}
	client := ""
	switch mode {
	case "trial":
		amount.Value = "1.00"
		returnURL = neutral
	case "telegram":
		client = uuid.NewString()
		returnURL = "https://t.me/SalesTestBot"
	}
	providerID := uuid.NewString()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != shop || pass != key {
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /me":
			json.NewEncoder(w).Encode(map[string]any{"account_id": shop, "test": true})
			return
		case "POST /payments":
			if count := creates.Add(1); mode == "trial" || mode == "telegram" {
				providerKey.Store(r.Header.Get("Idempotence-Key"))
			} else if count <= 2 {
				if count == 1 {
					providerKey.Store(r.Header.Get("Idempotence-Key"))
				} else if r.Header.Get("Idempotence-Key") != providerKey.Load() {
					t.Error("invoice key changed on retry")
				}
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			if r.Header.Get("Idempotence-Key") != providerKey.Load() {
				t.Error("provider key changed on retry")
			}

			var body struct {
				Metadata     map[string]string
				Capture      bool
				Amount       money
				Confirmation struct {
					Type      string
					ReturnURL string `json:"return_url"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Metadata["order_id"] == "" || body.Metadata["client_id"] != client || !body.Capture || body.Amount != amount || body.Confirmation.Type != "redirect" || body.Confirmation.ReturnURL != returnURL || uuid.Validate(r.Header.Get("Idempotence-Key")) != nil {
				t.Error("invalid provider request")
				w.WriteHeader(400)
				return
			}
		case "GET /payments/" + providerID:
		case "POST /refunds":
			if refuseRefund.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			var body struct {
				Payment string `json:"payment_id"`
				Amount  money
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Payment != providerID || body.Amount != amount || uuid.Validate(r.Header.Get("Idempotence-Key")) != nil {
				t.Error("invalid refund")
				w.WriteHeader(400)
				return
			}
			refunds.Add(1)
			fallthrough
		case "GET /refunds/refund-1":
			status := "succeeded"
			if refundPending.Load() {
				status = "pending"
			} else if cancelRefund.Load() {
				status = "canceled"
			}
			json.NewEncoder(w).Encode(map[string]any{"id": "refund-1", "payment_id": providerID, "amount": amount, "status": status,
				"created_at": "2026-12-21T11:00:00Z", "receipt_registration": "succeeded"})
			return
		default:
			w.WriteHeader(404)
			return
		}
		status := "pending"
		if confirmed.Load() {
			status = finalStatus
		}
		response := map[string]any{"id": providerID, "test": true, "paid": status == "succeeded", "amount": amount, "status": status,
			"recipient": map[string]string{"account_id": shop}, "created_at": "2026-12-21T10:00:00Z"}
		switch status {
		case "pending":
			response["confirmation"] = map[string]string{"confirmation_url": checkout}
			response["expires_at"] = "2099-12-21T11:00:00Z"
		case "succeeded":
			response["refundable"] = true
			response["receipt_registration"] = "succeeded"
			response["captured_at"] = "2026-12-21T10:01:00Z"
			response["income_amount"] = money{"121.08", "RUB"}
			response["refunded_amount"] = money{"0.00", "RUB"}
			if mode == "provider_refund" {
				response["refunded_amount"] = amount
			}
			response["payment_method"] = map[string]any{"type": "bank_card", "id": "private-method-token", "card": map[string]string{"last4": "5555"}}
		case "canceled":
			response["cancellation_details"] = map[string]string{"party": "payment_network", "reason": "insufficient_funds"}
		}
		if wrongAmount.Load() {
			response["amount"] = money{"125.01", "RUB"}
		}
		json.NewEncoder(w).Encode(response)
	}))
	defer remote.Close()
	s.provider.base = remote.URL
	routes := s.Routes()
	routes.Logger.SetOutput(&echoLogs)
	api := httptest.NewServer(routes)
	defer api.Close()
	t.Setenv("SALES_URL", api.URL)
	catalog, err := validator.LoadCatalog("../../../../api/src/workflow-blocks.schema.yaml")
	if err != nil {
		t.Fatal(err)
	}
	def := httptest.NewServer(validator.NewServer(db, catalog))
	defer def.Close()
	call := func(method, path string, body, out any, want int, headers ...string) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(method, path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err = io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: HTTP %d, wanted %d: %s", method, path, resp.StatusCode, want, data)
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := api.URL + "/api/sales/services/" + service + "/connection"
	const cookie = "s1_token=test-session"
	conn := models.SalesConnection{}
	settings := models.SalesConnectionSettings{ShopId: shop, SecretKey: key, ReturnUrl: returnURL}
	if mode == "trial" || mode == "telegram" {
		settings.ReturnUrl = ""
	}
	call("PUT", path, settings, nil, 401)
	if mode == "trial" {
		call("PUT", path, settings, nil, 422, "Cookie", cookie)
		settings.Test = true
	}
	call("PUT", path, settings, &conn, 200, "Cookie", cookie)
	if mode == "trial" {
		exec("INSERT INTO sales.connections(service_id,owner_id,shop_id,secret,return_url,test) VALUES($1,$2,'7890','unused','',false)", service, owner)
		call("PUT", path, settings, &conn, 200, "Cookie", cookie)
		var active models.SalesConnection
		call("GET", path, nil, &active, 200, "Cookie", cookie)
		if active.Test || active.ShopId != "7890" {
			t.Fatal("trial shop changed the live connection")
		}
		call("GET", path+"?test=true", nil, &active, 200, "Cookie", cookie)
		if !active.Test || active.Id != conn.Id {
			t.Fatal("wrong test connection")
		}
		trial := api.URL + "/api/sales/services/" + service + "/test-payment"
		idem := uuid.NewString()
		call("PUT", trial, nil, nil, 401, "Idempotency-Key", idem)
		setOwner(otherOwner)
		call("PUT", trial, nil, nil, 404, "Cookie", cookie, "Idempotency-Key", idem)
		setOwner(owner)
		var first, replayed models.SalesPayment
		call("PUT", trial, nil, &first, 200, "Cookie", cookie, "Idempotency-Key", idem)
		call("PUT", trial, nil, &replayed, 200, "Cookie", cookie, "Idempotency-Key", idem)
		if !first.Test || first.RunId != "" || first.PaymentUrl != checkout || first.Id != replayed.Id || creates.Load() != 1 {
			t.Fatal("trial was not isolated or idempotent")
		}
		confirmed.Store(true)
		call("POST", api.URL+"/api/sales/webhooks/yookassa/"+conn.Id, map[string]any{"type": "notification", "event": "payment.succeeded", "object": map[string]string{"id": providerID}}, nil, 200)
		item := api.URL + "/api/sales/payments/" + first.Id
		call("GET", item, nil, &replayed, 200, "Cookie", cookie)
		if replayed.Status != "succeeded" || replayed.RetryAvailable || replayed.EventDelivered {
			t.Fatal("trial triggered fulfillment")
		}
		var isolated bool
		if err := db.QueryRow(ctx, "SELECT run_id IS NULL AND next_check IS NULL AND client_id IS NULL FROM sales.payments WHERE id=$1", first.Id).Scan(&isolated); err != nil || !isolated {
			t.Fatal("unexpected trial state", err)
		}
		call("POST", item+"/refunds", nil, nil, 409, "Cookie", cookie, "Idempotency-Key", uuid.NewString())
		var list []models.SalesPayment
		call("GET", api.URL+"/api/sales/payments?serviceId="+service, nil, &list, 200, "Cookie", cookie)
		if len(list) != 0 {
			t.Fatal("trial appeared in sales history")
		}
		resp, err := http.Get(api.URL + "/api/sales/return")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		msg, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != 200 || string(msg) != "Окно можно закрыть" || resp.Header.Get("Location") != "" {
			t.Fatal("unexpected neutral return page", err)
		}
		return
	}
	if mode == "telegram" {
		exec("INSERT INTO dialogs.clients(id,display_name) VALUES($1,'Buyer')", client)
		t.Cleanup(func() { exec("DELETE FROM dialogs.clients WHERE id=$1", client) })
		dialog, channel := uuid.NewString(), uuid.NewString()
		exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES($1,$2,'private')", dialog, service)
		t.Cleanup(func() { exec("DELETE FROM dialogs.dialogs WHERE id=$1", dialog) })
		exec("INSERT INTO channels_gateway.channels(id,service_id,platform,external_bot_id,bot_username,secret) VALUES($1,$2,'telegram',$3,'SalesTestBot','unused')", channel, service, channel)
		t.Cleanup(func() { exec("DELETE FROM channels_gateway.channels WHERE id=$1", channel) })
		exec("INSERT INTO channels_gateway.channel_bindings(channel_id,external_chat_id,external_user_id,client_id,dialog_id) VALUES($1,'1','1',$2,$3)", channel, client, dialog)
		t.Cleanup(func() { exec("DELETE FROM channels_gateway.channel_bindings WHERE channel_id=$1", channel) })
		invoice := models.CreateSalesPayment{ServiceId: service, RunId: runID, OrderId: "order-1", ClientId: client, DialogId: dialog, Amount: models.SalesAmount{Value: "125.00", Currency: "RUB"}}
		call("POST", api.URL+"/api/sales/payments", invoice, nil, 200, "Authorization", "Bearer "+os.Getenv("SALES_API_TOKEN"), "Idempotency-Key", uuid.NewString())
		invoice.ClientId = uuid.NewString()
		if got := s.returnURL(ctx, invoice); got != neutral {
			t.Fatal("unrelated client returned to bot", got)
		}
		return
	}
	var ciphertext []byte
	if err = db.QueryRow(ctx, "SELECT secret FROM sales.connections WHERE id=$1", conn.Id).Scan(&ciphertext); err != nil || bytes.Contains(ciphertext, []byte(key)) || !conn.Test {
		t.Fatal("shop secret was not stored securely", err)
	}
	var wf graph.WorkflowDto
	user := "?userId=" + owner
	call("POST", def.URL+"/api/workflow-validator/workflow"+user, map[string]string{"serviceId": service}, &wf, 201)
	blocks := []graph.WorkflowBlockDto{
		{Id: "start", Type: "command", Metadata: `{"command":"/buy","scope":"entry","next":"invoice"}`},
		{Id: "invoice", Type: "create_invoice", Metadata: `{"amount":{"value":"125.00","currency":"RUB"},"description":"Урок","next":"link"}`},
		{Id: "link", Type: "send_message", Metadata: `{"text":{"ref":"invoice.result.paymentUrl"},"next":"wait"}`},
		{Id: "wait", Type: "wait_payment", Metadata: `{"paymentId":{"ref":"invoice.result.paymentId"},"onSucceeded":"paid","onCanceled":"cancel"}`},
		{Id: "paid", Type: "send_message", Metadata: `{"text":"Оплачено"}`},
		{Id: "internalReply", Type: "wait_message", Metadata: `{"next":"paid"}`},
		{Id: "cancel", Type: "send_message", Metadata: `{"text":"Отмена"}`},
	}
	call("POST", def.URL+"/api/workflow-validator/workflow/"+wf.WorkflowId+"/bulk/block"+user, graph.UpsertWorkflowBlocksRequest{Blocks: blocks}, nil, 204)
	start := engine.StartWorkflowRunRequest{RunId: runID, WorkflowId: wf.WorkflowId, EntryBlockId: "start"}
	call("POST", runner.URL+"/api/workflow-engine/run"+user, engine.StartWorkflowRunRequest{RunId: uuid.NewString(), WorkflowId: wf.WorkflowId, EntryBlockId: "internalReply"}, nil, 422)
	var state engine.WorkflowRunDto
	for range 2 {
		call("POST", runner.URL+"/api/workflow-engine/run"+user, start, &state, 200)
	}
	if state.Status != "waiting_payment" || creates.Load() != 3 {
		t.Fatalf("state %+v, %d provider creates", state, creates.Load())
	}
	history := api.URL + "/api/sales/payments?serviceId=" + service
	var payments []models.SalesPayment
	call("GET", history, nil, &payments, 200, "Cookie", cookie)
	if len(payments) != 1 || payments[0].PaymentUrl != checkout || payments[0].Status != "pending" {
		t.Fatal(payments)
	}
	id := payments[0].Id
	retry := api.URL + "/api/sales/services/" + service + "/payments/" + id + "/retry"
	pending := history + "&deliveryPending=true"
	assertReport := func(condition string) {
		t.Helper()
		var ok bool
		err := db.QueryRow(ctx, "SELECT count(*)=1 FROM sales.payment_analytics a WHERE payment_id=$1 AND ("+condition+")", id).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("payment report failed %q: %v", condition, err)
		}
	}
	assertReport(`amount=125.00 AND currency='RUB' AND test AND NOT paid AND verified_at IS NOT NULL
		AND provider_created_at='2026-12-21T10:00:00Z' AND expires_at IS NOT NULL AND captured_at IS NULL
		AND NOT (to_jsonb(a) ?| array['request','provider_request','secret','payment_url','return_url'])`)
	call("GET", history+"&deliveryPending=all", nil, nil, 400, "Cookie", cookie)
	call("GET", pending, nil, &payments, 200, "Cookie", cookie)
	if len(payments) != 0 {
		t.Fatal("unpaid invoice in delivery queue")
	}
	call("PUT", retry, nil, nil, 401)
	call("PUT", retry, nil, nil, 409, "Cookie", cookie)
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		if echoLogs.Len() != 0 {
			t.Error("sales request errors were also logged by Echo")
		}
		for _, private := range []string{key, checkout, returnURL, "test-session", providerID, "private-method-token", os.Getenv("SALES_API_TOKEN"), os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN")} {
			if strings.Contains(logs.String(), private) {
				t.Fatal("sensitive value in sales log")
			}
		}
		if mode == "" {
			checkPaymentLogs(t, logs.Bytes(), id, runID, finalStatus)
		}
	})
	setOwner(otherOwner)
	call("PUT", retry, nil, nil, 404, "Cookie", cookie)
	call("GET", path, nil, nil, 404, "Cookie", cookie)
	call("GET", history, nil, nil, 404, "Cookie", cookie)
	call("GET", api.URL+"/api/sales/payments/"+id, nil, nil, 404, "Cookie", cookie)
	call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 404, "Cookie", cookie)
	call("PUT", path, settings, nil, 404, "Cookie", cookie)
	invoice := models.CreateSalesPayment{ServiceId: service, RunId: runID, OrderId: "detached", Amount: models.SalesAmount{Value: "125.00", Currency: "RUB"}}
	call("POST", api.URL+"/api/sales/payments", invoice, nil, 409, "Authorization", "Bearer "+os.Getenv("SALES_API_TOKEN"), "Idempotency-Key", uuid.NewString())
	setOwner(owner)
	exec("UPDATE owners.services SET removed=true WHERE id=$1", service)
	call("GET", path, nil, nil, 404, "Cookie", cookie)
	call("GET", history, nil, nil, 404, "Cookie", cookie)
	call("POST", api.URL+"/api/sales/payments", invoice, nil, 404, "Authorization", "Bearer "+os.Getenv("SALES_API_TOKEN"), "Idempotency-Key", uuid.NewString())
	exec("UPDATE owners.services SET removed=false WHERE id=$1", service)
	trigger := api.URL + "/api/sales/internal/reconcile"
	call("POST", trigger, nil, nil, 401)
	call("POST", trigger, nil, nil, 204, "Authorization", "Bearer "+os.Getenv("SALES_API_TOKEN"))
	if creates.Load() != 3 {
		t.Fatal("provider received a request for an unavailable or transferred service")
	}
	call("POST", api.URL+"/api/sales/payments", map[string]string{}, nil, 401)
	forged := engine.SalesWorkflowEvent{ServiceId: service, PaymentId: id, Id: uuid.NewString(), PaymentStatus: "succeeded"}
	call("POST", runner.URL+"/api/workflow-engine/run/"+runID+"/events"+user, forged, nil, 403)
	call("POST", runner.URL+"/api/workflow-engine/payments/"+runID, forged, nil, 401)
	webhook := api.URL + "/api/sales/webhooks/yookassa/" + conn.Id
	notification := map[string]any{"type": "notification", "event": "payment.succeeded", "object": map[string]string{"id": providerID, "status": "succeeded"}}
	work := func() {
		t.Helper()
		if found, err := s.workPayment(ctx); !found || err != nil {
			t.Fatal("reconciliation", found, err)
		}
	}
	if finalStatus == "succeeded" {
		if mode == "polling" {
			for _, step := range []struct{ age, delay string }{
				{"1 minute", "1 minute"}, {"10 minutes", "5 minutes"}, {"3 hours", "30 minutes"}, {"2 days", "6 hours"},
			} {
				exec("UPDATE sales.payments SET created=now()-$2::text::interval,next_check=now() WHERE id=$1", id, step.age)
				work()
				assertReport("attempts=0 AND next_check-verified_at=interval '" + step.delay + "'")
			}
			return
		}
		// A stale pending payment gets one final check, then sleeps until notification.
		exec("UPDATE sales.payments SET created=now()-interval '8 days' WHERE id=$1", id)
	}
	call("POST", webhook, notification, nil, 200)
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if finalStatus == "succeeded" {
		var paused bool
		if err := db.QueryRow(ctx, "SELECT next_check IS NULL FROM sales.payments WHERE id=$1", id).Scan(&paused); err != nil || !paused {
			t.Fatalf("expected automatic polling to stop: %v, %v", paused, err)
		}
		call("PUT", retry, nil, nil, 204, "Cookie", cookie)
		call("PUT", retry, nil, nil, 409, "Cookie", cookie)
		work()
	}
	getRun := runner.URL + "/api/workflow-engine/run/" + runID + user
	call("GET", getRun, nil, &state, 200)
	if state.Status != "waiting_payment" {
		t.Fatal(state)
	}
	confirmed.Store(true)
	p, err := scanPayment(s.db.QueryRow(ctx, s.selectPayment()+"WHERE p.id=$1", id))
	if err != nil {
		t.Fatal(err)
	}
	wrongAmount.Store(true)
	if err := s.syncPayment(ctx, &p, &operationLog{}); err == nil || err.Error() != "payment_verification_failed" {
		t.Fatalf("unexpected verification result %v", err)
	}
	wrongAmount.Store(false)
	assertReport("status='pending' AND NOT paid AND income_amount IS NULL AND cancellation_reason IS NULL")
	if mode == "instant" || mode == "late" {
		if mode == "late" {
			exec("UPDATE sales.payments SET attempts=3,next_check=now()+interval '2 hours' WHERE id=$1", id)
		}
		call("POST", webhook, notification, nil, 200)
		call("POST", webhook, notification, nil, 200)
		assertReport("event_delivered AND paid")
		call("GET", getRun, nil, &state, 200)
		if state.Status != "completed" || creates.Load() != 3 {
			t.Fatal("webhook did not immediately settle existing invoice", state)
		}
		return
	}
	// A missed webhook leaves the terminal event for the next delivery attempt.
	exec("UPDATE sales.payments SET next_check=now() WHERE id=$1", id)
	work()
	if mode == "provider_refund" {
		work()
		assertReport("event_delivered AND refunded_amount=amount")
		var last string
		if err := db.QueryRow(ctx, "SELECT state->'messages'->-1->>'text' FROM workflow.runs WHERE id=$1", runID).Scan(&last); err != nil || last != "Возврат по заказу подтверждён." {
			t.Fatal("provider already confirmed refund", last, err)
		}
		call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 409, "Cookie", cookie, "Idempotency-Key", uuid.NewString())
		return
	}
	if strings.HasPrefix(mode, "refund") {
		if mode == "refund_after_ack" {
			work()
			assertReport("event_delivered")
			exec("UPDATE sales.payments SET delivered=false WHERE id=$1", id)
		}
		exec("UPDATE sales.payments SET attempts=3,next_check=now()+interval '1 hour' WHERE id=$1", id)
		refundPending.Store(mode == "refund_pending" || mode == "refund_canceled")
		call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 200, "Cookie", cookie, "Idempotency-Key", uuid.NewString())
		if refundPending.Load() {
			// The workflow must also reject a paid event already in flight when the refund started.
			inflight := engine.SalesWorkflowEvent{ServiceId: service, PaymentId: id, Id: p.eventID, PaymentStatus: "succeeded"}
			call("POST", runner.URL+"/api/workflow-engine/payments/"+runID, inflight, nil, 409, "Authorization", "Bearer "+os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN"))
			if err := s.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			assertReport("NOT event_delivered AND refund_status='pending'")
			call("GET", getRun, nil, &state, 200)
			if state.Status != "waiting_payment" {
				t.Fatal(state)
			}
			refundPending.Store(false)
			if mode == "refund_canceled" {
				cancelRefund.Store(true)
				exec("UPDATE sales.refunds SET next_check=now() WHERE payment_id=$1", id)
			} else {
				exec("UPDATE sales.refunds SET attempts=3 WHERE payment_id=$1", id)
				call("POST", webhook, map[string]any{"type": "notification", "event": "refund.succeeded", "object": map[string]string{"id": "refund-1"}}, nil, 200)
			}
		}
		if err := s.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		var replies []struct{ Text string }
		if err := db.QueryRow(ctx, "SELECT state->'messages' FROM workflow.runs WHERE id=$1", runID).Scan(&replies); err != nil {
			t.Fatal(err)
		}
		want := "Возврат по заказу подтверждён."
		if mode == "refund_canceled" || mode == "refund_after_ack" {
			want = "Оплачено"
		}
		if len(replies) != 2 || replies[1].Text != want {
			t.Fatalf("after refund: %+v", replies)
		}
		assertReport("event_delivered")
		return
	}
	if finalStatus == "succeeded" {
		assertReport(`paid AND refundable AND payment_method_type='bank_card' AND receipt_registration='succeeded'
			AND income_amount=121.08 AND income_currency='RUB' AND refunded_amount=0 AND NOT event_delivered
			AND captured_at='2026-12-21T10:01:00Z' AND to_jsonb(a)::text NOT LIKE '%private-method-token%'`)
		call("GET", pending, nil, &payments, 200, "Cookie", cookie)
		if len(payments) != 1 || payments[0].EventDelivered || payments[0].PaymentUrl != "" {
			t.Fatal("missing paid order or stale URL", payments)
		}
		setOwner(otherOwner)
		if claimed, err := s.workPayment(ctx); !claimed || err == nil {
			t.Fatal("expected delivery to stop after transfer", claimed, err)
		}
		setOwner(owner)
		call("GET", getRun, nil, &state, 200)
		if state.Status != "waiting_payment" {
			t.Fatal("delivery after transfer", state)
		}
		exec("UPDATE sales.payments SET attempts=0,next_check=now() WHERE id=$1", id)
		var deliveryStatus atomic.Int32
		deliveryStatus.Store(http.StatusUnauthorized)
		down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(int(deliveryStatus.Load()))
		}))
		defer down.Close()
		// A fresh worker shares the retry budget persisted by the previous worker.
		worker, err := New(salesDB)
		if err != nil {
			t.Fatal(err)
		}
		worker.engineURL = down.URL
		if err := worker.Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "http_status=401") {
			t.Fatalf("reconcile must report rejected credentials: %v", err)
		}
		deliveryStatus.Store(http.StatusServiceUnavailable)
		exec("UPDATE sales.payments SET attempts=0 WHERE id=$1", id)
		// Two events in the same batch must both be diagnosable.
		other := uuid.NewString()
		exec(`INSERT INTO sales.payments(id,service_id,run_id,order_id,attempt_id,connection_id,request,provider_request,provider_id,status)
			SELECT $2,service_id,run_id,order_id,gen_random_uuid(),connection_id,request,provider_request,gen_random_uuid()::text,status
			FROM sales.payments WHERE id=$1`, id, other)
		for attempt := 1; attempt <= 3; attempt++ {
			exec("UPDATE sales.payments SET next_check=now() WHERE id=$1", id)
			if err := worker.Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "http_status=503") {
				t.Fatalf("attempt %d must report upstream error: %v", attempt, err)
			}
			if attempt == 1 {
				if !strings.Contains(logs.String(), `"payment_id":"`+other+`"`) {
					t.Error("second deferred payment missing from reconciliation logs")
				}
				exec("DELETE FROM sales.payments WHERE id=$1", other)
			}
			var scheduled bool
			if err := db.QueryRow(ctx, "SELECT attempts=$2 AND next_check>now() FROM sales.payments WHERE id=$1", id, attempt).Scan(&scheduled); err != nil || !scheduled {
				t.Fatalf("missing persisted retry %d: scheduled=%t err=%v", attempt, scheduled, err)
			}
		}
		exec("UPDATE sales.payments SET next_check=now() WHERE id=$1", id)
		if claimed, err := s.workPayment(ctx); claimed || err != nil {
			t.Fatal("payment retry budget not enforced", claimed, err)
		}
		call("GET", pending, nil, &payments, 200, "Cookie", cookie)
		if len(payments) != 1 || !payments[0].RetryAvailable {
			t.Fatal("owner cannot find stopped delivery")
		}
		call("PUT", retry, nil, nil, 204, "Cookie", cookie)
		call("PUT", retry, nil, nil, 409, "Cookie", cookie)

		// The engine acknowledged the event but the DB connection was lost before marking delivery.
		interruptedDB, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer interruptedDB.Close()
		ack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			interruptedDB.Close()
			w.WriteHeader(http.StatusOK)
		}))
		defer ack.Close()
		interrupted := *s
		interrupted.db, interrupted.engineURL = interruptedDB, ack.URL
		if claimed, err := interrupted.workPayment(ctx); !claimed || err == nil || !strings.Contains(err.Error(), "mark_payment_delivered") {
			t.Fatalf("expected a failure after acknowledgement, got %v, %v", claimed, err)
		}
		exec("UPDATE sales.payments SET attempts=0,next_check=now() WHERE id=$1", id)
	}
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	// Simulate loss of the delivery acknowledgement after the engine committed.
	call("PUT", retry, nil, nil, 409, "Cookie", cookie)
	call("GET", pending, nil, &payments, 200, "Cookie", cookie)
	if len(payments) != 0 || creates.Load() != 3 {
		t.Fatal("unexpected repeat payment or queued delivery")
	}
	exec("UPDATE sales.payments SET delivered=false,next_check=now() WHERE id=$1", id)
	work()
	call("POST", webhook, notification, nil, 200)
	call("GET", getRun, nil, &state, 200)
	if state.Status != "completed" {
		t.Fatal(state)
	}
	expected := "Оплачено"
	if finalStatus == "canceled" {
		expected = "Отмена"
	}
	var messages []struct{ Text string }
	if err = db.QueryRow(ctx, "SELECT state->'messages' FROM workflow.runs WHERE id=$1", runID).Scan(&messages); err != nil || len(messages) != 2 || messages[0].Text != "Урок\nК оплате 125.00 RUB.\n"+checkout || messages[1].Text != expected {
		t.Fatal("messages", messages, err)
	}
	refundKey := uuid.NewString()
	if finalStatus == "canceled" {
		call("GET", history, nil, &payments, 200, "Cookie", cookie)
		assertReport("NOT paid AND cancellation_reason='insufficient_funds' AND cancellation_party='payment_network' AND event_delivered")
		if len(payments) != 1 || payments[0].Status != "canceled" || payments[0].PaymentUrl != "" || !payments[0].EventDelivered {
			t.Fatal(payments)
		}
		call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 409, "Cookie", cookie, "Idempotency-Key", refundKey)
		return
	}
	refuseRefund.Store(true)
	call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 502, "Cookie", cookie, "Idempotency-Key", refundKey)
	for range 3 {
		exec("UPDATE sales.refunds SET next_check=now() WHERE payment_id=$1", id)
		call("POST", trigger, nil, nil, 503, "Authorization", "Bearer "+os.Getenv("SALES_API_TOKEN"))
	}
	exec("UPDATE sales.refunds SET next_check=now() WHERE payment_id=$1", id)
	if claimed, err := s.workRefund(ctx); claimed || err != nil {
		t.Fatal("refund retry budget not enforced", claimed, err)
	}
	refuseRefund.Store(false)
	refundPending.Store(true)
	for range 2 {
		call("POST", api.URL+"/api/sales/payments/"+id+"/refunds", nil, nil, 200, "Cookie", cookie, "Idempotency-Key", refundKey)
	}
	exec("UPDATE sales.refunds SET created=now()-interval '8 days',next_check=now() WHERE payment_id=$1", id)
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var paused bool
	if err := db.QueryRow(ctx, "SELECT next_check IS NULL FROM sales.refunds WHERE payment_id=$1", id).Scan(&paused); err != nil || !paused {
		t.Fatalf("expected refund polling to stop: %v, %v", paused, err)
	}
	refundPending.Store(false)
	assertReport("refund_status='pending' AND refunded_amount=0")
	call("POST", webhook, map[string]any{"type": "notification", "event": "refund.succeeded", "object": map[string]string{"id": "refund-1"}}, nil, 200)
	if err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	call("GET", history, nil, &payments, 200, "Cookie", cookie)
	if refunds.Load() != 1 || len(payments) != 1 || payments[0].Status != "succeeded" || payments[0].RefundStatus != "succeeded" {
		t.Fatal("refund and history", payments)
	}
	assertReport(`amount=125.00 AND refunded_amount=125.00 AND refund_status='succeeded' AND provider_refund_id='refund-1'
		AND refund_verified_at IS NOT NULL AND provider_refund_created_at='2026-12-21T11:00:00Z' AND refund_receipt_registration='succeeded'`)
	exec("UPDATE sales.payments SET delivered=false,attempts=3,next_check=now() WHERE id=$1", id)
	call("PUT", retry, nil, nil, 409, "Cookie", cookie)

	closedDB, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	closedDB.Close()
	worker := *s
	worker.db = closedDB
	if err := worker.Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "phase=claim_payment") {
		t.Fatalf("database failure must fail the job: %v", err)
	}
}
