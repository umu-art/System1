package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"s1_workflow_engine_api/handlers"
	"s1_workflow_engine_api/models"

	"system1/scenario/internal/workflowhttp"
)

type handler struct {
	db        *pgxpool.Pool
	messaging *Messaging
	env       string
}

func NewServer(db *pgxpool.Pool, env string, messaging *Messaging) *echo.Echo {
	e := workflowhttp.NewServer(db, `SELECT r.current_block_id, r.status, r.variables, r.state,
		r.dialog_id, r.client_id, s.owner_id, s.removed, w.service_id, b.workflow_id, b.id, b.type, b.metadata,
		i.id, i.run_id, o.run_id, o.sequence, o.text, o.next_attempt
		FROM workflow.runs r
		JOIN owners.services s ON s.id = r.service_id
		CROSS JOIN workflow_validator.workflows w
		CROSS JOIN workflow_validator.blocks b
		CROSS JOIN workflow.inbound_messages i
		CROSS JOIN workflow.outbound_messages o
		WHERE false`)
	workflowhttp.SetTemporaryUserID(e, func(path string) bool {
		const prefix = "/v1/workflow/run"
		return path == prefix || (strings.HasPrefix(path, prefix+"/") &&
			path != prefix+"/info" && path != prefix+"/validate")
	})
	handlers.RouteWorkflowAPI(e, &handler{db: db, messaging: messaging, env: env})
	return e
}

func (h *handler) GetWorkflowInfo(c echo.Context) error {
	return c.JSON(http.StatusOK, models.ServiceInfoDto{Service: "s1-workflow-engine", Env: h.env})
}

func (h *handler) ValidateScenario(c echo.Context) error {
	return echo.NewHTTPError(http.StatusNotImplemented, "Use the workflow validator API")
}

func (h *handler) StartWorkflowRun(c echo.Context) error {
	var body models.StartWorkflowRunRequest
	if err := workflowhttp.ReadJSON(c, &body); err != nil {
		return err
	}
	runID, err := workflowhttp.UUID(body.RunId, "runId")
	if err != nil {
		return err
	}
	workflowID, err := workflowhttp.UUID(body.WorkflowId, "workflowId")
	if err != nil {
		return err
	}
	if body.EntryBlockId == "" {
		return echo.NewHTTPError(http.StatusBadRequest, "entryBlockId is required")
	}

	recipient, err := readParticipant(body.DialogId, body.ClientId)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	current, err := loadRun(ctx, h.db, runID, false)
	if errors.Is(err, pgx.ErrNoRows) {
		current, err = h.start(ctx, runID, workflowID, body.EntryBlockId, recipient)
	}
	if err != nil {
		return runError(err)
	}
	if current.WorkflowID != workflowID || current.EntryBlock != body.EntryBlockId || current.Recipient != recipient {
		return echo.NewHTTPError(http.StatusConflict, "runId is already used with different start parameters")
	}
	return writeRun(c, current)
}

func readParticipant(dialogID, clientID string) (participant, error) {
	if dialogID == "" && clientID == "" {
		return participant{}, nil
	}
	dialogID, err := workflowhttp.UUID(dialogID, "dialogId")
	if err != nil {
		return participant{}, err
	}
	clientID, err = workflowhttp.UUID(clientID, "clientId")
	if err != nil {
		return participant{}, err
	}
	return participant{DialogID: dialogID, ClientID: clientID}, nil
}

func (h *handler) start(ctx context.Context, runID, workflowID, entry string, recipient participant) (*run, error) {
	snapshot, serviceID, err := h.loadSnapshot(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	first, exists := snapshot[entry]
	if !exists {
		return nil, echo.NewHTTPError(http.StatusNotFound, "Entry block not found")
	}
	var params parameters
	if err := json.Unmarshal(first.Metadata, &params); err != nil {
		return nil, fmt.Errorf("decode entry block %q: %w", entry, err)
	}
	if first.Type != "wait_message" && (first.Type != "command" || params.Scope != "entry") {
		return nil, echo.NewHTTPError(http.StatusUnprocessableEntity, "Entry block must be wait_message or an entry command")
	}

	if recipient.DialogID != "" {
		if h.messaging == nil {
			return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "Dialog messaging is unavailable")
		}
		if serviceID != temporaryDialogServiceID {
			return nil, echo.NewHTTPError(http.StatusNotFound, "Workflow is outside the configured dialog service")
		}
		member, err := h.messaging.dialogs.hasParticipant(ctx, recipient)
		if err != nil {
			return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "Dialog lookup unavailable").SetInternal(err)
		}
		if !member {
			return nil, echo.NewHTTPError(http.StatusNotFound, "Dialog participant not found")
		}
	}

	current := newRun(runID, workflowID, entry, snapshot)
	current.Recipient = recipient
	current.advance("")
	err = pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		ownerID := workflowhttp.TemporaryUserID(ctx)
		inserted, err := insertRun(ctx, tx, current, serviceID, &ownerID)
		if err != nil {
			return err
		}
		if !inserted {
			current, err = loadRun(ctx, tx, runID, false)
		}
		return err
	})
	return current, err
}

func insertRun(ctx context.Context, tx pgx.Tx, current *run, serviceID string, ownerID *string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO workflow.runs (id, workflow_id, entry_block_id, service_id, snapshot,
			current_block_id, status, variables, state, dialog_id, client_id)
		SELECT $1, $2, $3, s.id, $5, NULLIF($6, ''), $7, $8, $9, NULLIF($11, '')::uuid, NULLIF($12, '')::uuid
		FROM owners.services s WHERE s.id = $4 AND ($10::uuid IS NULL OR s.owner_id = $10) AND NOT s.removed
		ON CONFLICT (id) DO NOTHING`,
		current.ID, current.WorkflowID, current.EntryBlock, serviceID, current.Graph,
		current.BlockID, current.Status, current.Variables, current.Data, ownerID,
		current.Recipient.DialogID, current.Recipient.ClientID)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, enqueueReplies(ctx, tx, current, 0)
}

const workflowSnapshot = `COALESCE((
	SELECT jsonb_object_agg(b.id, jsonb_build_object('type', b.type, 'metadata', b.metadata))
	FROM workflow_validator.blocks b WHERE b.workflow_id = w.id
), '{}'::jsonb)`

func (h *handler) loadSnapshot(ctx context.Context, workflowID string) (graph, string, error) {
	var snapshot graph
	var serviceID string
	err := h.db.QueryRow(ctx, `
		SELECT w.service_id::text, `+workflowSnapshot+`
		FROM workflow_validator.workflows w
		JOIN owners.services s ON s.id = w.service_id
		WHERE w.id = $1 AND s.owner_id = $2 AND NOT s.removed`,
		workflowID, workflowhttp.TemporaryUserID(ctx)).Scan(&serviceID, &snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", echo.NewHTTPError(http.StatusNotFound, "Workflow not found")
	}
	if err != nil {
		return nil, "", fmt.Errorf("load workflow snapshot: %w", err)
	}
	return snapshot, serviceID, nil
}

func (h *handler) GetWorkflowRun(c echo.Context) error {
	runID, err := workflowhttp.UUID(c.Param("runId"), "runId")
	if err != nil {
		return err
	}
	current, err := loadRun(c.Request().Context(), h.db, runID, false)
	if err != nil {
		return runError(err)
	}
	return writeRun(c, current)
}

func (h *handler) GetMessageWorkflowRun(c echo.Context) error {
	id, err := workflowhttp.UUID(c.Param("messageId"), "messageId")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	current, err := scanRun(h.db.QueryRow(ctx, `SELECT `+runColumns+`
		FROM workflow.inbound_messages i
		JOIN workflow.runs r ON r.id = i.run_id
		JOIN owners.services s ON s.id = r.service_id
		WHERE i.id = $1 AND s.owner_id = $2 AND NOT s.removed`, id, workflowhttp.TemporaryUserID(ctx)))
	if err != nil {
		return runError(err)
	}
	return writeRun(c, current)
}

func (h *handler) AcceptWorkflowRunEvent(c echo.Context) error {
	runID, err := workflowhttp.UUID(c.Param("runId"), "runId")
	if err != nil {
		return err
	}
	var body models.WorkflowRunEventRequest
	if err := workflowhttp.ReadJSON(c, &body); err != nil {
		return err
	}
	body.EventId, err = workflowhttp.UUID(body.EventId, "eventId")
	if err != nil {
		return err
	}
	isMessage := body.Text != "" && body.PaymentId == "" && body.PaymentStatus == ""
	isPayment := body.Text == "" && body.PaymentId != "" && (body.PaymentStatus == "succeeded" || body.PaymentStatus == "canceled")
	if !isMessage && !isPayment {
		return echo.NewHTTPError(http.StatusBadRequest, "Provide text or a paymentId with a final paymentStatus")
	}

	ctx := c.Request().Context()
	var current *run
	err = pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		var err error
		current, err = loadRun(ctx, tx, runID, true)
		if err != nil {
			return err
		}
		if isMessage && current.Recipient.DialogID != "" {
			return echo.NewHTTPError(http.StatusConflict, "Dialog text must come from s1-dialogs")
		}
		if previous, exists := current.Data.Events[body.EventId]; exists {
			if previous != body {
				return echo.NewHTTPError(http.StatusConflict, "eventId is already used with different data")
			}
			return nil
		}
		_, waitKey, err := selectWait(ctx, tx, current.ID, "", participant{}, body)
		if errors.Is(err, pgx.ErrNoRows) {
			return echo.NewHTTPError(http.StatusConflict, "Run is not waiting for this event")
		}
		if err != nil {
			return err
		}
		sent := len(current.Data.Messages)
		if err := current.acceptAt(waitKey, body); err != nil {
			return echo.NewHTTPError(http.StatusConflict, err.Error())
		}
		ownerID := workflowhttp.TemporaryUserID(ctx)
		return saveProgress(ctx, tx, current, sent, &ownerID)
	})
	if err != nil {
		return runError(err)
	}
	return writeRun(c, current)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const runColumns = `r.id::text, r.workflow_id::text, r.entry_block_id, r.snapshot,
	COALESCE(r.current_block_id, ''), r.status, r.variables, r.state,
	COALESCE(r.dialog_id::text, ''), COALESCE(r.client_id::text, ''), COALESCE(r.updated, r.created)`

func loadRun(ctx context.Context, db rowQuerier, id string, lock bool) (*run, error) {
	query := `SELECT ` + runColumns + `
		FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
		WHERE r.id = $1 AND s.owner_id = $2 AND NOT s.removed`
	if lock {
		query += " FOR UPDATE OF r"
	}
	current, err := scanRun(db.QueryRow(ctx, query, id, workflowhttp.TemporaryUserID(ctx)))
	if err != nil {
		return nil, fmt.Errorf("load run: %w", err)
	}
	return current, nil
}

func scanRun(row pgx.Row) (*run, error) {
	var current run
	var opened time.Time
	err := row.Scan(&current.ID, &current.WorkflowID, &current.EntryBlock, &current.Graph,
		&current.BlockID, &current.Status, &current.Variables, &current.Data,
		&current.Recipient.DialogID, &current.Recipient.ClientID, &opened)
	if err != nil {
		return nil, err
	}
	if len(current.Data.Waits) == 0 && (current.Status == waitingMessage || current.Status == waitingPayment) {
		var p parameters
		if err := json.Unmarshal(current.Graph[current.BlockID].Metadata, &p); err != nil {
			return nil, fmt.Errorf("decode saved wait %q: %w", current.BlockID, err)
		}
		current.registerWait(current.BlockID, p, opened)
	}
	return &current, nil
}

func saveProgress(ctx context.Context, tx pgx.Tx, current *run, sent int, ownerID *string) error {
	tag, err := tx.Exec(ctx, `
		UPDATE workflow.runs r
		SET current_block_id = NULLIF($2, ''), status = $3, variables = $4, state = $5, updated = now()
		FROM owners.services s
		WHERE r.id = $1 AND s.id = r.service_id AND NOT s.removed
		  AND ($6::uuid IS NULL OR s.owner_id = $6)`,
		current.ID, current.BlockID, current.Status, current.Variables, current.Data, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return enqueueReplies(ctx, tx, current, sent)
}

func runError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return echo.NewHTTPError(http.StatusNotFound, "Run not found")
	}
	return err
}

func writeRun(c echo.Context, r *run) error {
	input, err := json.Marshal(r.Variables.Input)
	if err != nil {
		return err
	}
	state, err := json.Marshal(r.Variables.State)
	if err != nil {
		return err
	}
	results, err := json.Marshal(r.Data.Results)
	if err != nil {
		return err
	}
	messages := make([]models.WorkflowRunMessage, 0, len(r.Data.Messages))
	for _, m := range r.Data.Messages {
		messages = append(messages, models.WorkflowRunMessage{BlockId: m.BlockId, Text: m.Text,
			Media: string(m.Media), Buttons: string(m.Buttons), DialogsStatus: m.DialogsStatus})
	}
	return c.JSON(http.StatusOK, models.WorkflowRunDto{RunId: r.ID, WorkflowId: r.WorkflowID, Status: r.Status,
		BlockId: r.BlockID, Error: r.Data.Error, Input: string(input), State: string(state), Results: string(results), Messages: messages})
}
