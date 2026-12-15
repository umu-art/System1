package executor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	dialogsapi "s1_dialogs_api/models"
)

func TestReplyButtonsReachDialogs(t *testing.T) {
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
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner, service, dialog := uuid.NewString(), uuid.NewString(), uuid.NewString()
	defer exec("DELETE FROM owners.owners WHERE id=$1", owner)
	defer exec("DELETE FROM owners.services WHERE id=$1", service)
	defer exec("DELETE FROM dialogs.dialogs WHERE service_id=$1", service)
	defer exec("DELETE FROM workflow.runs WHERE service_id=$1", service)
	exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'Button','Test',$2)", owner, owner+"@example.invalid")
	exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$2,'Buttons')", service, owner)
	exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES ($1,$2,'private')", dialog, service)

	r := newRun(uuid.NewString(), uuid.NewString(), "welcome", graph{
		"welcome": {Type: "send_message", Metadata: json.RawMessage(`{"text":"Выберите","buttons":[{"text":"Кофе","command":"/drink_coffee"},{"text":"Оплатить","url":{"ref":"input.link"}}],"next":"broken"}`)},
		"broken":  {Type: "send_message", Metadata: json.RawMessage(`{"text":"Сломанная ссылка","buttons":[{"text":"Открыть","url":{"ref":"input.broken"}}],"next":"plain"}`)},
		"plain":   {Type: "send_message", Metadata: json.RawMessage(`{"text":"Без кнопок","next":"choice"}`)},
		"choice":  {Type: "wait_message", Metadata: json.RawMessage(`{}`)},
	})
	r.ServiceID = service
	r.Recipient = participant{DialogID: dialog, ClientID: uuid.NewString()}
	r.Variables.Input["link"] = "https://pay.example/1"
	r.Variables.Input["broken"] = "https://pay.example/a b"
	r.advance(ctx, "")
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		_, err := insertRun(ctx, tx, r, service, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	replies := make(chan dialogsapi.CreateMessageRequest, 2)
	dialogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var reply dialogsapi.CreateMessageRequest
		if err := json.NewDecoder(req.Body).Decode(&reply); err != nil {
			t.Error(err)
		}
		for _, b := range reply.Buttons {
			if strings.Contains(b.Url, " ") {
				w.WriteHeader(400)
				return
			}
		}
		replies <- reply
		w.WriteHeader(201)
	}))
	defer dialogs.Close()
	m := Messaging{db: db, dialogs: dialogsClient{baseURL: dialogs.URL, http: dialogs.Client()}}
	for i := range 3 {
		if ok, err := m.sendReply(ctx); err != nil || !ok {
			t.Fatalf("reply %d: %v %v", i, ok, err)
		}
	}
	first, second := <-replies, <-replies
	want := []dialogsapi.MessageButton{{Text: "Кофе", Command: "/drink_coffee"}, {Text: "Оплатить", Url: "https://pay.example/1"}}
	if first.Text != "Выберите" || !slices.Equal(first.Buttons, want) || second.Text != "Без кнопок" || second.Buttons != nil {
		t.Fatalf("unexpected replies: %+v %+v", first, second)
	}
	saved, err := scanRun(db.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow.runs r WHERE r.id=$1", r.ID))
	if err != nil || saved.Data.Messages[1].DialogsStatus != "rejected" {
		t.Fatalf("unexpected run: %+v %v", saved, err)
	}
}
