package executor

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	dialogsapi "s1_dialogs_api/models"
)

func routeMessage(ctx context.Context, tx pgx.Tx, message dialogsapi.MessageDto, serviceID, eventID string) (*run, error) {
	event := runEvent{EventId: eventID, Text: message.Text}
	if len(message.FileIds) > 0 {
		err := tx.QueryRow(ctx, `SELECT
            COALESCE(array_agg(f.id::text ORDER BY i.n), '{}'::text[]),
            COALESCE(jsonb_agg(jsonb_build_object(
                'id', f.id, 'kind', f.kind, 'mimeType', f.mime_type,
                'size', f.size, 'name', COALESCE(f.name, '')
            ) ORDER BY i.n), '[]'::jsonb)
        FROM unnest($1::uuid[]) WITH ORDINALITY AS i(id, n)
        JOIN files.files f ON f.id = i.id
        WHERE f.service_id = $2 AND (f.dialog_id IS NULL OR f.dialog_id = $3) AND NOT f.removed`,
			message.FileIds, serviceID, message.DialogId).Scan(&event.FileIDs, &event.Files)
		if err != nil {
			return nil, err
		}
		if len(event.FileIDs) == 0 && event.Text == "" {
			return nil, nil
		}
	}
	recipient := participant{DialogID: message.DialogId, ClientID: message.ClientId}
	runID, key, err := selectWait(ctx, tx, "", serviceID, recipient, event)
	var current *run
	if err == nil {
		current, err = scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow.runs r WHERE r.id = $1", runID))
		if err != nil {
			return nil, err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	isCommand := strings.HasPrefix(event.Text, "/")
	if isCommand && (current == nil || current.Graph[current.Data.Waits[key].BlockID].Type != "command") {
		next, handled, err := enterWorkflow(ctx, tx, serviceID, recipient, event, "command")
		if err != nil || handled {
			return next, err
		}
	}
	if current == nil {
		if isCommand {
			return nil, nil
		}
		next, _, err := enterWorkflow(ctx, tx, serviceID, recipient, event, "wait_message")
		return next, err
	}
	if err := current.loadDialogVariables(ctx, tx); err != nil {
		return nil, err
	}
	sent := len(current.Data.Messages)
	if err := current.acceptAt(ctx, key, event); err != nil {
		return nil, err
	}
	return current, saveProgress(ctx, tx, current, sent, nil)
}

// Старые снимки содержат единственную точку ожидания; до первой записи читаем её из current_block_id.
func selectWait(ctx context.Context, tx pgx.Tx, runID, serviceID string, recipient participant, event runEvent) (string, string, error) {
	var id, key string
	err := tx.QueryRow(ctx, `
		SELECT r.id::text, wait.key FROM workflow.runs r
		CROSS JOIN LATERAL jsonb_each(CASE
			WHEN r.current_block_id IS NULL THEN '{}'::jsonb
			WHEN r.state ? 'waits' THEN r.state -> 'waits'
			ELSE jsonb_build_object(
				CASE WHEN r.status = 'waiting_payment' THEN 'payment:' || (r.state ->> 'paymentId')
				     ELSE 'block:' || r.current_block_id END,
				jsonb_build_object('blockId', r.current_block_id, 'opened', COALESCE(r.updated, r.created),
				                   'paymentId', r.state ->> 'paymentId'))
			END) wait
		CROSS JOIN LATERAL (SELECT r.snapshot -> (wait.value ->> 'blockId') AS block) b
		WHERE r.status IN ('waiting_message', 'waiting_payment') AND
			(r.id = NULLIF($1, '')::uuid OR
			 (r.service_id = NULLIF($2, '')::uuid AND r.dialog_id = NULLIF($3, '')::uuid AND r.client_id = NULLIF($4, '')::uuid))
		  AND ((($5::text <> '' OR $7) AND b.block ->> 'type' = 'wait_message')
		       OR ($8::text <> '' AND b.block ->> 'type' = 'command' AND b.block -> 'metadata' ->> 'command' = $8)
		       OR ($6::text <> '' AND wait.value ->> 'paymentId' = $6))
		ORDER BY (b.block ->> 'type' = 'command') DESC,
			COALESCE((b.block -> 'metadata' ->> 'priority')::numeric, 0) DESC,
			(wait.value ->> 'opened')::timestamptz DESC, r.id, wait.key
		LIMIT 1 FOR UPDATE OF r`, runID, serviceID, recipient.DialogID, recipient.ClientID, event.Text, event.PaymentId, len(event.FileIDs) > 0, commandName(event.Text)).Scan(&id, &key)
	return id, key, err
}

func enterWorkflow(ctx context.Context, tx pgx.Tx, serviceID string, recipient participant, event runEvent, entryType string) (*run, bool, error) {
	var workflowID, entryID string
	var snapshot graph
	var matches int
	err := tx.QueryRow(ctx, `
		SELECT w.id::text, entry.id, count(*) OVER (), `+workflowSnapshot+`
		FROM workflow_validator.workflows w JOIN workflow_validator.blocks entry ON entry.workflow_id = w.id
		WHERE w.service_id = $1 AND entry.type = $2 AND entry.metadata ->> 'scope' = 'entry'
		  AND ($2 <> 'command' OR entry.metadata ->> 'command' = $3)
		LIMIT 1`, serviceID, entryType, commandName(event.Text)).Scan(&workflowID, &entryID, &matches, &snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if matches > 1 {
		slog.Warn("multiple workflow entries match the incoming message", "service_id", serviceID, "matches", matches)
		return nil, true, nil
	}

	if entryType == "command" {
		current, err := remindActiveRun(ctx, tx, workflowID, entryID, serviceID, recipient, event)
		if current != nil || err != nil {
			return current, true, err
		}
	}
	current := newRun(uuid.NewSHA1(uuid.NameSpaceOID, []byte(serviceID+"/"+workflowID+"/"+event.EventId)).String(), workflowID, entryID, snapshot)
	current.ServiceID = serviceID
	current.Recipient = recipient
	if err := current.loadDialogVariables(ctx, tx); err != nil {
		return nil, false, err
	}
	current.advance(ctx, event.Text)
	if entryType == "wait_message" {
		if err := current.acceptAt(ctx, "block:"+entryID, event); err != nil {
			return nil, false, err
		}
	} else {
		current.Data.Events[event.EventId] = event
	}
	inserted, err := insertRun(ctx, tx, current, serviceID, nil)
	if err != nil {
		return nil, false, err
	}
	if !inserted {
		return nil, true, nil
	}
	return current, true, current.saveDialogVariables(ctx, tx)
}

func remindActiveRun(ctx context.Context, tx pgx.Tx, workflowID, entryID, serviceID string, recipient participant, event runEvent) (*run, error) {
	current, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+`
		FROM workflow.runs r
		WHERE r.workflow_id = $1 AND r.entry_block_id = $2 AND r.service_id = $3
		  AND r.dialog_id = $4 AND r.client_id = $5 AND r.status IN ('waiting_message', 'waiting_payment', 'waiting_http')
          AND NOT (r.state @> '{"testPayments":true}'::jsonb)
		ORDER BY r.created DESC, r.id LIMIT 1 FOR UPDATE OF r`,
		workflowID, entryID, serviceID, recipient.DialogID, recipient.ClientID))
	if err == nil {
		sent := len(current.Data.Messages)
		reply := storedMessage{BlockId: current.BlockID, Text: "Сценарий уже запущен и ожидает сообщение."}
		switch current.Status {
		case waitingPayment:
			reply, err = current.paymentReminder(ctx, tx)
			if err != nil {
				return nil, err
			}
		case waitingHTTP:
			reply.Text = "Сценарий уже запущен и ожидает ответ внешнего сервиса."
		}
		current.Data.Events[event.EventId] = event
		current.addMessage(reply)
		return current, saveProgress(ctx, tx, current, sent, nil)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	return nil, nil
}

func commandName(text string) string {
	if !strings.HasPrefix(text, "/") {
		return ""
	}
	return strings.Fields(text)[0]
}
