package executor

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
)

func TestRouteMessageScopesLookupsToDialogService(t *testing.T) {
	for _, tc := range []struct {
		text    string
		wantCmd string
	}{
		{"/start", "/start"},
		{"/start clientId-123", "/start"},
		{"hello", ""},
	} {
		t.Run(tc.text, func(t *testing.T) {
			serviceID := uuid.NewString()
			tx := &routingLookupTx{}
			message := dialogsapi.MessageDto{
				DialogId: uuid.NewString(),
				ClientId: uuid.NewString(),
				Text:     tc.text,
			}

			current, err := routeMessage(context.Background(), tx, message, serviceID, uuid.NewString())
			if err != nil || current != nil {
				t.Fatalf("no matching run or entry: got run %v, error %v", current, err)
			}
			if len(tx.lookups) != 2 {
				t.Fatalf("got %d lookups, want an active run lookup and an entry lookup", len(tx.lookups))
			}
			if got := tx.lookups[0][1]; got != serviceID {
				t.Errorf("active run lookup used service %v, want %s", got, serviceID)
			}
			if got := tx.lookups[0][7]; got != tc.wantCmd {
				t.Errorf("active run lookup used command %v, want %q", got, tc.wantCmd)
			}
			if got := tx.lookups[1][0]; got != serviceID {
				t.Errorf("entry lookup used service %v, want %s", got, serviceID)
			}
			if got := tx.lookups[1][2]; got != tc.wantCmd {
				t.Errorf("entry lookup used command %v, want %q", got, tc.wantCmd)
			}
		})
	}
}

type routingLookupTx struct {
	pgx.Tx
	lookups [][]any
}

func (tx *routingLookupTx) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	tx.lookups = append(tx.lookups, args)
	return missingRoutingRow{}
}

type missingRoutingRow struct{}

func (missingRoutingRow) Scan(...any) error { return pgx.ErrNoRows }
