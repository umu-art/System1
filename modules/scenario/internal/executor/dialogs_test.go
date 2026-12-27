package executor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	dialogsapi "s1_dialogs_api/models"
)

func TestHasParticipant(t *testing.T) {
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

	owner, service, otherService := uuid.NewString(), uuid.NewString(), uuid.NewString()
	dialog, client, otherClient := uuid.NewString(), uuid.NewString(), uuid.NewString()
	member := participant{DialogID: dialog, ClientID: client}
	for _, tc := range []struct {
		name      string
		serviceID string
		recipient participant
		change    string
		id        string
		want      bool
	}{
		{name: "active private dialog", serviceID: service, recipient: member, want: true},
		{name: "another client", serviceID: service, recipient: participant{DialogID: dialog, ClientID: otherClient}},
		{name: "another service", serviceID: otherService, recipient: member},
		{name: "client blocked bot", serviceID: service, recipient: member, change: "UPDATE dialogs.dialogs SET status='client_blocked_bot' WHERE id=$1", id: dialog},
		{name: "removed dialog", serviceID: service, recipient: member, change: "UPDATE dialogs.dialogs SET removed=true WHERE id=$1", id: dialog},
		{name: "removed participant", serviceID: service, recipient: member, change: "UPDATE dialogs.dialog_clients SET removed=true WHERE dialog_id=$1", id: dialog},
		{name: "removed service", serviceID: service, recipient: member, change: "UPDATE owners.services SET removed=true WHERE id=$1", id: service},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := tx.Exec(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec("INSERT INTO owners.owners(id,first_name,last_name,email) VALUES ($1,'Participant','Test',$2)", owner, owner+"@example.invalid")
			exec("INSERT INTO owners.services(id,owner_id,name) VALUES ($1,$3,'Participant'), ($2,$3,'Other')", service, otherService, owner)
			exec("INSERT INTO dialogs.dialogs(id,service_id,type) VALUES ($1,$2,'private')", dialog, service)
			exec("INSERT INTO dialogs.clients(id,display_name) VALUES ($1,'Participant'), ($2,'Other')", client, otherClient)
			exec("INSERT INTO dialogs.dialog_clients(dialog_id,client_id) VALUES ($1,$2)", dialog, client)
			if tc.change != "" {
				exec(tc.change, tc.id)
			}
			got, err := hasParticipant(ctx, tx, tc.serviceID, tc.recipient)
			if err != nil || got != tc.want {
				t.Fatalf("hasParticipant = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestReceiveMessageUsesInternalRoutes(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	id := uuid.New()
	defer func() {
		if _, err := db.Exec(t.Context(), "DELETE FROM workflow.inbound_messages WHERE id=$1", id); err != nil {
			t.Error(err)
		}
	}()

	var routes []string
	dialogs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var request dialogsapi.MessageRequest
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil || req.Method != http.MethodPost || request.MessageId != id.String() {
			t.Errorf("unexpected dialogs request: %s %s %+v, %v", req.Method, req.URL.Path, request, err)
		}
		routes = append(routes, req.URL.Path)
		switch req.URL.Path {
		case "/internal/dialogs/message/take":
			_ = json.NewEncoder(w).Encode(dialogsapi.MessageDto{
				Id: id.String(), DialogId: uuid.NewString(), ServiceId: uuid.NewString(), ClientId: uuid.NewString(),
				Direction: dialogsapi.MESSAGEDIRECTION_INBOUND, Text: "hello",
			})
		case "/internal/dialogs/message/processed":
		default:
			t.Errorf("unexpected dialogs request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dialogs.Close()

	m := &Messaging{db: db, dialogs: dialogsClient{baseURL: dialogs.URL, http: dialogs.Client()}}
	if err := m.receiveMessage(ctx, id); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/internal/dialogs/message/take", "/internal/dialogs/message/processed"}; !slices.Equal(routes, want) {
		t.Errorf("dialogs routes = %v, want %v", routes, want)
	}
	var recorded bool
	if err := db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM workflow.inbound_messages WHERE id=$1)", id).Scan(&recorded); err != nil || !recorded {
		t.Errorf("inbound message recorded = %v, %v", recorded, err)
	}
}
