package executor

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"

	"s1_workflow_engine_api/handlers"
	"s1_workflow_engine_api/models"

	"system1/scenario/internal/paymentconfig"
	"system1/scenario/internal/workflowhttp"
)

type handler struct {
	db        *pgxpool.Pool
	messaging *Messaging
}

func NewServer(db *pgxpool.Pool, messaging *Messaging) *echo.Echo {
	e := workflowhttp.NewServer(db, `SELECT r.current_block_id, r.status, r.variables, r.state, r.next_http_poll_at, q.run_id, q.sequence_number, q.ready_at, q.completed_at,
		r.dialog_id, r.client_id, s.owner_id, s.removed, w.service_id, b.workflow_id, b.id, b.type, b.metadata,
		i.id, i.run_id, o.run_id, o.sequence, o.text, o.next_attempt
		FROM workflow.runs r
		JOIN owners.services s ON s.id = r.service_id
		CROSS JOIN workflow_validator.workflows w
		CROSS JOIN workflow_validator.blocks b
		CROSS JOIN workflow.inbound_messages i
		CROSS JOIN workflow.outbound_messages o
		CROSS JOIN workflow.http_requests q
		WHERE false`)
	workflowhttp.SetTemporaryUserID(e, func(path string) bool {
		const prefix = "/api/workflow-engine/run"
		return path == prefix || strings.HasPrefix(path, prefix+"/")
	})
	handlers.RouteWorkflowAPI(e, &handler{db: db, messaging: messaging})
	return e
}

func authorizeOwnerRun(request *http.Request, snapshot graph, testPayments bool) error {
	if !testPayments && !graphUsesCredentials(snapshot) {
		return nil
	}
	return workflowhttp.RequireGraphOwner(workflowhttp.WithOwnerRequest(request))
}

func (h *handler) StartWorkflowRun(c echo.Context) error {
	return h.startWorkflowRun(c, false)
}

func (h *handler) StartWorkflowTestRun(c echo.Context) error {
	return h.startWorkflowRun(c, true)
}

func (h *handler) startWorkflowRun(c echo.Context, testPayments bool) error {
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
		current, err = h.start(c.Request(), runID, workflowID, body.EntryBlockId, recipient, testPayments)
	} else if err == nil {
		err = authorizeOwnerRun(c.Request(), current.Graph, current.Data.TestPayments)
	}
	if err != nil {
		return runError(err)
	}
	if current.WorkflowID != workflowID || current.EntryBlock != body.EntryBlockId || current.Recipient != recipient || current.Data.TestPayments != testPayments {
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

func (h *handler) start(request *http.Request, runID, workflowID, entry string, recipient participant, testPayments bool) (*run, error) {
	ctx := request.Context()
	snapshot, serviceID, err := h.loadSnapshot(ctx, workflowID)
	if err != nil {
		return nil, err
	}
	if err := authorizeOwnerRun(request, snapshot, testPayments); err != nil {
		return nil, err
	}
	if testPayments {
		var connected bool
		if err := h.db.QueryRow(ctx, `SELECT EXISTS (SELECT FROM sales.connections
        WHERE service_id=$1 AND owner_id=$2 AND active AND test)`, serviceID, workflowhttp.TemporaryUserID(ctx)).Scan(&connected); err != nil {
			return nil, err
		}
		if !connected {
			return nil, echo.NewHTTPError(http.StatusConflict, "Подключите тестовый магазин ЮKassa в разделе «Оплата»")
		}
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

	// A legacy graph can start at a wait_message for previews. For a paid
	// workflow only declared entry points may start a new run.
	if first.Type == "wait_message" && params.Scope != "entry" {
		for _, b := range snapshot {
			if b.Type == "create_invoice" || b.Type == "wait_payment" {
				return nil, echo.NewHTTPError(422, "Payment workflows require an entry block")
			}
		}
	}
	if recipient.DialogID != "" {
		if h.messaging == nil {
			return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "Dialog messaging is unavailable")
		}
		member, err := h.messaging.dialogs.hasParticipant(ctx, serviceID, recipient)
		if err != nil {
			return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "Dialog lookup unavailable").SetInternal(err)
		}
		if !member {
			return nil, echo.NewHTTPError(http.StatusNotFound, "Dialog participant not found")
		}
	}

	current := newRun(runID, workflowID, entry, snapshot)
	current.Data.TestPayments = testPayments
	current.ServiceID = serviceID
	current.Recipient = recipient
	err = pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		ctx := withCredentialDB(ctx, tx)
		if err := current.loadDialogVariables(ctx, tx); err != nil {
			return err
		}
		ownerID := workflowhttp.TemporaryUserID(ctx)
		inserted, err := insertRun(ctx, tx, current, serviceID, &ownerID)
		if err != nil {
			return err
		}
		if !inserted {
			current, err = loadRun(ctx, tx, runID, false)
			return err
		}
		current.advance(ctx, "")
		return saveProgress(ctx, tx, current, 0, &ownerID)
	})
	return current, err
}

func insertRun(ctx context.Context, tx pgx.Tx, current *run, serviceID string, ownerID *string) (bool, error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO workflow.runs (id, workflow_id, entry_block_id, service_id, snapshot,
			current_block_id, status, variables, state, dialog_id, client_id, next_http_poll_at)
		SELECT $1, $2, $3, s.id, $5, NULLIF($6, ''), $7, $8, $9, NULLIF($11, '')::uuid, NULLIF($12, '')::uuid, $13
		FROM owners.services s WHERE s.id = $4 AND ($10::uuid IS NULL OR s.owner_id = $10) AND NOT s.removed
		ON CONFLICT (id) DO NOTHING`,
		current.ID, current.WorkflowID, current.EntryBlock, serviceID, current.Graph,
		current.BlockID, current.Status, current.Variables, current.Data, ownerID,
		current.Recipient.DialogID, current.Recipient.ClientID, current.NextHTTPPollAt)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, enqueueRunWork(ctx, tx, current, 0)
}

const workflowSnapshot = `COALESCE(w.compiled_graph, (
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
	if err := authorizeOwnerRun(c.Request(), current.Graph, current.Data.TestPayments); err != nil {
		return err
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
	if err := authorizeOwnerRun(c.Request(), current.Graph, current.Data.TestPayments); err != nil {
		return err
	}
	return writeRun(c, current)
}

func (h *handler) AcceptWorkflowRunEvent(c echo.Context) error {
	var body runEvent
	if err := workflowhttp.ReadJSON(c, &body); err != nil {
		return err
	}
	if body.PaymentId != "" || body.PaymentStatus != "" {
		return echo.NewHTTPError(403, "Payment results require service authentication")
	}
	if body.FileIDs != nil {
		return echo.NewHTTPError(400, "File attachments must come from s1-dialogs")
	}
	if body.Text == "" {
		return echo.NewHTTPError(400, "Text is required")
	}
	return h.acceptEvent(c, body, "")
}

func (h *handler) AcceptSalesEvent(c echo.Context) error {
	token := os.Getenv("ENGINE_PAYMENT_EVENT_TOKEN")
	if len(token) < 32 || subtle.ConstantTimeCompare([]byte(c.Request().Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		return echo.NewHTTPError(401)
	}
	var in models.SalesWorkflowEvent
	if err := workflowhttp.ReadJSON(c, &in); err != nil {
		return err
	}
	if _, err := workflowhttp.UUID(in.ServiceId, "serviceId"); err != nil {
		return err
	}
	if in.PaymentId == "" || (in.PaymentStatus != "succeeded" && in.PaymentStatus != "canceled" && in.PaymentStatus != "refunded") {
		return echo.NewHTTPError(400, "Invalid payment event")
	}
	return h.acceptEvent(c, runEvent{EventId: in.Id, PaymentId: in.PaymentId, PaymentStatus: in.PaymentStatus}, in.ServiceId)
}

func (h *handler) acceptEvent(c echo.Context, body runEvent, serviceID string) error {
	runID, err := workflowhttp.UUID(c.Param("runId"), "runId")
	if err != nil {
		return err
	}
	body.EventId, err = workflowhttp.UUID(body.EventId, "eventId")
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	var current *run
	err = pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		var err error
		var owner *string
		if serviceID == "" {
			id := workflowhttp.TemporaryUserID(ctx)
			owner = &id
			current, err = loadRun(ctx, tx, runID, true)
		} else {
			current, err = scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM workflow.runs r WHERE r.id=$1 AND r.service_id=$2 FOR UPDATE", runID, serviceID))
		}
		if err != nil {
			return err
		}
		if serviceID == "" {
			if err := authorizeOwnerRun(c.Request(), current.Graph, current.Data.TestPayments); err != nil {
				return err
			}
		}
		if serviceID == "" && current.Recipient.DialogID != "" {
			return echo.NewHTTPError(http.StatusConflict, "Dialog text must come from s1-dialogs")
		}
		if previous, exists := current.Data.Events[body.EventId]; exists {
			// A lost acknowledgement can be followed by a refund of the same payment.
			if serviceID != "" && previous.PaymentId == body.PaymentId && previous.PaymentStatus == "succeeded" && body.PaymentStatus == "refunded" {
				return nil
			}
			if !reflect.DeepEqual(previous, body) {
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
		// Workflow payment IDs are opaque. Only UUIDs can identify a sales refund.
		if id, parseErr := uuid.Parse(body.PaymentId); serviceID != "" && body.PaymentStatus == "succeeded" && parseErr == nil {
			if err := paymentconfig.LockResult(ctx, tx, id.String()); err != nil {
				return err
			}
			var refund bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM sales.refunds WHERE payment_id=$1 AND status<>'canceled')
             OR EXISTS (SELECT FROM sales.payments WHERE id=$1 AND (refund_check_at IS NOT NULL OR provider_refunded_amount>=amount))`, id.String()).Scan(&refund); err != nil {
				return err
			}
			if refund {
				return echo.NewHTTPError(http.StatusConflict, "Payment is being refunded")
			}
		}
		if err := current.loadDialogVariables(ctx, tx); err != nil {
			return err
		}
		sent := len(current.Data.Messages)
		if err := current.acceptAt(withCredentialDB(ctx, tx), waitKey, body); err != nil {
			return echo.NewHTTPError(http.StatusConflict, err.Error())
		}
		if serviceID != "" {
			// s1-sales checked the current service owner before sending this authenticated event.
			return persistProgress(ctx, tx, current, sent, "WHERE r.id=$1 AND r.service_id=$6", serviceID)
		}
		return saveProgress(ctx, tx, current, sent, owner)
	})
	if err != nil {
		return runError(err)
	}
	return writeRun(c, current)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const runColumns = `r.id::text, r.workflow_id::text, r.service_id::text, r.entry_block_id, r.snapshot,
	COALESCE(r.current_block_id, ''), r.status, r.variables, r.state,
	COALESCE(r.dialog_id::text, ''), COALESCE(r.client_id::text, ''), COALESCE(r.updated, r.created),
	r.next_http_poll_at`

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

func scanRun(row pgx.Row, trailing ...any) (*run, error) {
	var current run
	var opened time.Time
	fields := []any{&current.ID, &current.WorkflowID, &current.ServiceID, &current.EntryBlock, &current.Graph,
		&current.BlockID, &current.Status, &current.Variables, &current.Data,
		&current.Recipient.DialogID, &current.Recipient.ClientID, &opened,
		&current.NextHTTPPollAt}
	if err := row.Scan(append(fields, trailing...)...); err != nil {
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
	return persistProgress(ctx, tx, current, sent, `FROM owners.services s
  WHERE r.id=$1 AND s.id=r.service_id AND NOT s.removed AND ($6::uuid IS NULL OR s.owner_id=$6)`, ownerID)
}

func persistProgress(ctx context.Context, tx pgx.Tx, current *run, sent int, scope string, scopeID any) error {
	if err := current.saveDialogVariables(ctx, tx); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE workflow.runs r
  SET current_block_id=NULLIF($2,''),status=$3,variables=$4,state=$5,next_http_poll_at=$7,updated=now()
  `+scope, current.ID, current.BlockID, current.Status, current.Variables, current.Data, scopeID, current.NextHTTPPollAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return enqueueRunWork(ctx, tx, current, sent)
}

func runError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return echo.NewHTTPError(http.StatusNotFound, "Run not found")
	}
	return err
}

func writeRun(c echo.Context, r *run) error {
	out := models.WorkflowRunDto{
		RunId: r.ID, WorkflowId: r.WorkflowID, Status: r.Status, BlockId: r.BlockID, Error: r.Data.Error, TestPayments: r.Data.TestPayments,
	}
	if r.Data.TestPayments && r.Status == waitingPayment && uuid.Validate(r.Data.PaymentID) == nil {
		out.TestPaymentId = r.Data.PaymentID
	}
	return c.JSON(http.StatusOK, out)
}
