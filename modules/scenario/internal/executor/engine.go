package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"system1/scenario/internal/components"

	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"s1_workflow_engine_api/models"
)

const (
	waitingMessage = "waiting_message"
	waitingPayment = "waiting_payment"
	waitingHTTP    = "waiting_http"
	completed      = "completed"
	failed         = "failed"
)

type block = components.Block
type graph = components.Graph

type participant struct {
	DialogID string
	ClientID string
}

// Stored in workflow.runs.state for replay detection across engine versions.
type runEvent struct {
	Files         []any                        `json:"-"`
	FileIDs       []string                     `json:"fileIds,omitempty"`
	EventId       string                       `json:"eventId"`
	Text          string                       `json:"text,omitempty"`
	PaymentId     string                       `json:"paymentId,omitempty"`
	PaymentStatus models.WorkflowPaymentStatus `json:"paymentStatus,omitempty"`
}

type run struct {
	ServiceID      string
	ID             string
	WorkflowID     string
	EntryBlock     string
	BlockID        string
	Status         string
	Variables      runVariables
	Dialog         dialogVariables
	Graph          graph
	Recipient      participant
	Data           runState
	NextHTTPPollAt *time.Time
	PendingHTTP    *queuedHTTPRequest
}

type runVariables struct {
	Input map[string]any `json:"input"`
	State map[string]any `json:"state"`
}

type waitRegistration struct {
	BlockID    string    `json:"blockId"`
	Opened     time.Time `json:"opened"`
	Persistent bool      `json:"persistent,omitempty"`
	PaymentID  string    `json:"paymentId,omitempty"`
	Amount     any       `json:"amount,omitempty"`
}

type runState struct {
	TestPayments bool                        `json:"testPayments,omitempty"`
	HTTPPoll     *httpPollState              `json:"httpPoll,omitempty"`
	Frames       map[string]components.Frame `json:"frames,omitempty"`
	Waits        map[string]waitRegistration `json:"waits,omitempty"`
	Error        string                      `json:"error,omitempty"`
	PaymentID    string                      `json:"paymentId,omitempty"`
	Steps        int                         `json:"steps"`
	Results      map[string]any              `json:"results"`
	Messages     []storedMessage             `json:"messages"`
	Events       map[string]runEvent         `json:"events"`
}

type parameters struct {
	SyntaxVersion     int
	Expect            string
	Assign            []assignment
	Invalid, Conflict string
	Scope             string
	ResetAfterReceive *bool
	Command           string
	SaveAs            string
	Next              string
	OnError           string
	OnSucceeded       string
	OnCanceled        string
	Default           string
	Ref               string
	Text              any
	Media             any
	FileIDs           any
	Value             any
	PaymentID         any
	Cases             []condition
	Buttons           []map[string]any
}

type condition struct {
	Expr      string
	Predicate string
	Ref       string
	Transform string
	Value     any
	Next      string
}

func newRun(id, workflowID, entry string, snapshot graph) *run {
	return &run{
		ID: id, WorkflowID: workflowID, EntryBlock: entry, Graph: snapshot,
		BlockID: entry, Variables: runVariables{Input: map[string]any{}, State: map[string]any{}},
		Data: runState{
			Results: map[string]any{}, Messages: []storedMessage{},
			Events: map[string]runEvent{},
		},
	}
}

type storedMessage struct {
	FileIDs       []string        `json:"fileIds,omitempty"`
	BlockId       string          `json:"blockId"`
	Text          string          `json:"text,omitempty"`
	Media         json.RawMessage `json:"media,omitempty"`
	Buttons       json.RawMessage `json:"buttons,omitempty"`
	DialogsStatus string          `json:"dialogsStatus,omitempty"`
}

// Limit how long one continuous run segment spends before issuing more outbound requests.
const inlineHTTPBudget = 150 * time.Second

func (r *run) advance(ctx context.Context, eventText string) {
	r.advanceSegment(ctx, eventText, 0, nil)
}

func (r *run) advanceSegment(ctx context.Context, eventText string, steps int, httpDeadline *time.Time) {
	if r.Status == failed {
		return
	}
	for ; r.BlockID != ""; steps++ {
		if steps >= 128 || r.Data.Steps >= 10000 {
			r.fail(errors.New("Execution step limit exceeded"))
			return
		}
		id := r.BlockID
		current, exists := r.Graph[id]
		if !exists {
			r.fail(fmt.Errorf("Block %q is missing", id))
			return
		}
		var params parameters
		if err := json.Unmarshal(current.Metadata, &params); err != nil {
			r.fail(fmt.Errorf("Invalid metadata for block %q: %w", id, err))
			return
		}

		r.Data.Steps++
		r.Status = ""
		if current.Type == "http" {
			r.scheduleHTTPRequest(eventText, steps+1, httpDeadline)
			return
		}
		next, err := r.execute(ctx, id, current.Type, params, eventText)
		if err != nil {
			if params.OnError == "" {
				r.fail(err)
				return
			}
			next = params.OnError
		}
		if r.Status == waitingHTTP {
			return
		}
		if r.Status != "" {
			r.registerWait(id, params, time.Now().UTC())
			return
		}
		r.BlockID = next
	}
	r.finishBranch()
}

func (r *run) registerWait(id string, p parameters, opened time.Time) string {
	if r.Data.Waits == nil {
		r.Data.Waits = make(map[string]waitRegistration)
	}
	wait := waitRegistration{BlockID: id, Opened: opened}
	key := "block:" + id
	if r.Status == waitingPayment {
		wait.PaymentID = r.Data.PaymentID
		wait.Amount = r.invoiceAmount(wait.PaymentID)
		key = "payment:" + wait.PaymentID
	} else {
		r.Data.PaymentID = ""
		wait.Persistent = r.Graph[id].Type == "wait_message" && p.ResetAfterReceive != nil && !*p.ResetAfterReceive
	}
	r.Data.Waits[key] = wait
	return key
}

func (r *run) finishBranch() {
	var latest string
	for key, wait := range r.Data.Waits {
		if wait.Persistent {
			continue
		}
		previous := r.Data.Waits[latest]
		if latest == "" || wait.Opened.After(previous.Opened) || (wait.Opened.Equal(previous.Opened) && key < latest) {
			latest = key
		}
	}
	if latest != "" {
		wait := r.Data.Waits[latest]
		r.BlockID, r.Data.PaymentID = wait.BlockID, wait.PaymentID
		r.Status = waitingMessage
		if wait.PaymentID != "" {
			r.Status = waitingPayment
		}
		return
	}
	r.Status = completed
	r.BlockID, r.Data.PaymentID = "", ""
	r.Data.Waits = nil
}

func (r *run) execute(ctx context.Context, id, kind string, p parameters, eventText string) (string, error) {
	next := p.Next
	switch kind {
	case "command":
		if p.Scope == "run" {
			r.Status = waitingMessage
		}
	case "wait_message":
		r.Status = waitingMessage
	case "wait_payment":
		paymentID, err := r.paymentID(p, eventText)
		if err != nil {
			return "", err
		}
		r.Data.PaymentID = paymentID
		r.Status = waitingPayment
	case "send_message":
		message, err := r.message(p, eventText)
		if err != nil {
			return "", err
		}
		r.addMessage(message)
	case "$enter", "$return":
		return r.component(id, kind, eventText)
	case "set":
		return r.changeVariables(id, p, eventText)
	case "handoff_support":
		err := errors.New("Передача в поддержку ещё не подключена")
		r.Data.Results[id] = map[string]any{"error": err.Error(), "code": "handoff_unavailable"}
		return "", err
	case "poll_http":
		return "", r.beginHTTPPoll(id, eventText)
	case "condition":
		return r.choose(p, eventText)
	case "set_value", "add_value":
		value, err := r.resolve(p.Value, eventText)
		if err != nil {
			return "", err
		}
		if err := r.writeVariable(kind, p.Ref, value); err != nil {
			return "", err
		}
	case "create_invoice":
		return r.createInvoice(ctx, id, p)
	default:
		return "", fmt.Errorf("Unsupported block type %q", kind)
	}
	return next, nil
}

func (r *run) addMessage(message storedMessage) {
	if r.Recipient.DialogID != "" {
		message.DialogsStatus = "pending"
	}
	r.Data.Messages = append(r.Data.Messages, message)
}

func (r *run) acceptAt(ctx context.Context, key string, event runEvent) error {
	wait, exists := r.Data.Waits[key]
	if !exists {
		return errors.New("Run is not waiting for this event")
	}
	id := wait.BlockID
	current := r.Graph[id]
	var p parameters
	if err := json.Unmarshal(current.Metadata, &p); err != nil {
		return fmt.Errorf("Invalid metadata for block %q", id)
	}
	if wait.PaymentID != "" {
		if event.PaymentId != wait.PaymentID {
			return errors.New("Run is waiting for a different payment")
		}
		r.Data.Results[id] = map[string]any{
			"paymentId": event.PaymentId, "status": event.PaymentStatus, "amount": wait.Amount,
		}
		r.BlockID = p.OnSucceeded
		if event.PaymentStatus == "canceled" {
			r.BlockID = p.OnCanceled
		}
		if event.PaymentStatus == "refunded" {
			r.addMessage(storedMessage{BlockId: id, Text: paymentNotice("", "succeeded")})
			r.BlockID = ""
		}
	} else {
		if (event.Text == "" && len(event.FileIDs) == 0) || (current.Type == "command" && commandName(event.Text) != p.Command) {
			return errors.New("Run is waiting for a different message")
		}
		if current.Type == "wait_message" {
			ids := make([]any, len(event.FileIDs))
			for i, fileID := range event.FileIDs {
				ids[i] = fileID
			}
			if event.Files == nil {
				event.Files = []any{}
			}
			r.Data.Results[id] = map[string]any{"text": event.Text, "fileIds": ids, "files": event.Files}
			if p.SaveAs != "" {
				r.Variables.Input[p.SaveAs] = event.Text
			}
		}
		r.BlockID = p.Next
	}
	if !wait.Persistent {
		delete(r.Data.Waits, key)
	}
	r.Data.PaymentID = ""
	r.Data.Events[event.EventId] = event
	r.advance(ctx, event.Text)
	return nil
}

func (r *run) fail(err error) {
	r.Status = failed
	r.NextHTTPPollAt, r.Data.HTTPPoll = nil, nil
	r.PendingHTTP = nil
	r.Data.PaymentID = ""
	r.Data.Waits = nil
	r.Data.Error = err.Error()
}

func (r *run) choose(p parameters, eventText string) (string, error) {
	for _, branch := range p.Cases {
		if branch.Expr != "" {
			ok, err := r.predicate(branch.Expr, eventText, nil)
			if err != nil {
				return "", err
			}
			if ok {
				return branch.Next, nil
			}
			continue
		}
		value, err := r.read(branch.Ref, eventText)
		if err != nil {
			return "", err
		}
		if branch.Transform == "length" {
			text, ok := value.(string)
			if !ok {
				return "", errors.New("Length requires a string")
			}
			value = float64(utf8.RuneCountInString(text))
		}
		switch branch.Predicate {
		case "eq":
			if reflect.DeepEqual(value, branch.Value) {
				return branch.Next, nil
			}
		case "lt", "gt":
			left, leftOK := value.(float64)
			right, rightOK := branch.Value.(float64)
			if !leftOK || !rightOK {
				return "", errors.New("lt and gt require numbers")
			}
			if (branch.Predicate == "lt" && left < right) ||
				(branch.Predicate == "gt" && left > right) {
				return branch.Next, nil
			}
		}
	}
	return p.Default, nil
}

func (r *run) resolve(value any, eventText string) (any, error) {
	if ref, ok := value.(map[string]any); ok && len(ref) == 1 {
		if path, ok := ref["ref"].(string); ok {
			return r.read(path, eventText)
		}
	}
	return value, nil
}

func (r *run) read(path, eventText string) (any, error) {
	if path == "event.text" && eventText != "" {
		return eventText, nil
	}
	if suffix, ok := strings.CutPrefix(path, "input."); ok {
		return lookup(r.Variables.Input, suffix, path)
	}
	if scope := r.Graph[r.BlockID].Scope; scope != "" {
		f := r.Data.Frames[scope]
		for prefix, root := range map[string]map[string]any{"args.": f.Args, "config.": f.Config, "local.": f.Local} {
			if suffix, ok := strings.CutPrefix(path, prefix); ok {
				return lookup(root, suffix, path)
			}
		}
	}
	if suffix, ok := strings.CutPrefix(path, "state."); ok {
		return lookup(r.Variables.State, suffix, path)
	}
	if suffix, ok := strings.CutPrefix(path, "dialog."); ok {
		value, err := lookup(r.Dialog.values, suffix, path)
		if err == nil || (suffix != "result" && !strings.HasPrefix(suffix, "result.")) {
			return value, err
		}
	}
	for end := len(path); end > 0; {
		index := strings.LastIndex(path[:end], ".result")
		if index < 0 {
			break
		}
		id := path[:index]
		suffix := path[index+len(".result"):]
		key := id
		if scope := r.Graph[r.BlockID].Scope; scope != "" {
			key = scope + "/" + id
		}
		if value, exists := r.Data.Results[key]; exists && (suffix == "" || strings.HasPrefix(suffix, ".")) {
			return lookup(value, strings.TrimPrefix(suffix, "."), path)
		}
		end = index
	}
	return nil, fmt.Errorf("Reference %q is undefined", path)
}

func lookup(value any, suffix, path string) (any, error) {
	if suffix == "" {
		return value, nil
	}
	for key := range strings.SplitSeq(suffix, ".") {
		if slice, ok := value.([]any); ok {
			idx, err := strconv.Atoi(key)
			if err != nil || idx < 0 || idx >= len(slice) {
				return nil, fmt.Errorf("Reference %q is undefined", path)
			}
			value = slice[idx]
			continue
		}
		mapping, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("Reference %q is undefined", path)
		}
		value, ok = mapping[key]
		if !ok {
			return nil, fmt.Errorf("Reference %q is undefined", path)
		}
	}
	return value, nil
}
