package executor

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRepeatCommandWhileWaitingForPayment(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated TEST_DATABASE_URL")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}

	owner, service, dialog, client := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	conn, id := uuid.NewString(), uuid.NewString()
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'Repeat','Test',$2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$2,'Repeat')", service, owner)
	exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES ($1,$2,'private')", dialog, service)
	exec("INSERT INTO sales.connections(id,service_id,owner_id,shop_id,test,secret,return_url) VALUES ($1,$2,$3,'shop',true,'x','https://example.invalid')", conn, service, owner)
	r := newRun(uuid.NewString(), uuid.NewString(), "buy", graph{
		"buy":  {Type: "command", Metadata: json.RawMessage(`{"command":"/buy","scope":"entry","next":"wait"}`)},
		"wait": {Type: "wait_payment", Metadata: json.RawMessage(`{"paymentId":"` + id + `"}`)},
	})
	r.ServiceID = service
	r.Recipient = participant{DialogID: dialog, ClientID: client}
	r.Variables.Input["product"] = "lesson"
	r.advance(ctx, "/buy")
	if _, err := insertRun(ctx, tx, r, service, nil); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO sales.payments(id,service_id,connection_id,run_id,client_id,order_id,attempt_id,request,provider_request,
		provider_id,payment_url,status,next_check,verified_at)
		VALUES($1,$2,$3,$4,$5,'order',gen_random_uuid(),'{"amount":{"value":"125.00","currency":"RUB"},"description":"Урок"}',
			'{}','provider','https://example.invalid/pay','pending',now()+interval '30 seconds',now())`, id, service, conn, r.ID, client)

	check := func(want string, button bool) {
		t.Helper()
		current, err := remindActiveRun(ctx, tx, r.WorkflowID, "buy", service, r.Recipient, runEvent{EventId: uuid.NewString(), Text: "/buy"})
		if err != nil || current == nil || current.ID != r.ID || current.Data.PaymentID != id || current.Variables.Input["product"] != "lesson" || current.Status != waitingPayment {
			t.Fatalf("lost active order: %v, %v", current, err)
		}
		msg := current.Data.Messages[len(current.Data.Messages)-1]
		if !strings.Contains(msg.Text, want) || strings.Contains(string(msg.Buttons), "https://example.invalid/pay") != button {
			t.Fatalf("unexpected reminder: %s %s", msg.Text, msg.Buttons)
		}
	}
	check("Урок\nК оплате 125.00 RUB.", true)
	exec("UPDATE dialogs.dialogs SET type='group' WHERE id=$1", dialog)
	check("Ожидаем подтверждение", false)
	exec("UPDATE dialogs.dialogs SET type='private' WHERE id=$1", dialog)
	exec("UPDATE sales.payments SET client_id=gen_random_uuid() WHERE id=$1", id)
	check("Ожидаем подтверждение", false)
	exec("UPDATE sales.payments SET client_id=$2,expires_at=now() WHERE id=$1", id, client)
	check("Ожидаем подтверждение", false)
	exec("UPDATE sales.payments SET expires_at=NULL,next_check=now() WHERE id=$1", id)
	check("Ожидаем подтверждение", false)
	exec("UPDATE sales.payments SET status='canceled' WHERE id=$1", id)
	check("Платёж отменён", false)
	exec("UPDATE sales.payments SET status='succeeded',paid=true WHERE id=$1", id)
	check("Оплата получена", false)
	exec("INSERT INTO sales.refunds(payment_id,request_key,status) VALUES($1,gen_random_uuid(),'succeeded')", id)
	check("Возврат по заказу подтверждён", false)
}
