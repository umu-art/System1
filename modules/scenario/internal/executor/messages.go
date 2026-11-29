package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"golang.org/x/sync/errgroup"

	dialogsapi "s1_dialogs_api/models"
	"s1_workflow_api/models"
)

const (
	inboundQueue  = "s1.dialogs.inbound"
	retryDelay    = time.Second
	sendRetry     = 5 * time.Second
	rabbitTimeout = 5 * time.Second
)

type Messaging struct {
	db        *pgxpool.Pool
	dialogs   dialogsClient
	rabbitURL string
}

func NewMessaging(db *pgxpool.Pool, dialogsURL, rabbitURL string) (*Messaging, error) {
	dialogs, err := newDialogsClient(dialogsURL)
	if err != nil {
		return nil, err
	}
	if _, err := amqp.ParseURI(rabbitURL); err != nil || rabbitURL == "" {
		return nil, errors.New("RABBITMQ_URL must be an AMQP(S) URL")
	}
	return &Messaging{db: db, dialogs: dialogs, rabbitURL: rabbitURL}, nil
}

func (m *Messaging) Run(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		for ctx.Err() == nil {
			err := m.consume(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn("workflow inbound queue interrupted", "error", err)
			}
			pause(ctx, retryDelay)
		}
		return nil
	})
	group.Go(func() error {
		for ctx.Err() == nil {
			sent, err := m.sendReply(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn("workflow outbound queue interrupted", "error", err)
			}
			if err != nil || !sent {
				pause(ctx, retryDelay)
			}
		}
		return nil
	})
	return group.Wait()
}

func pause(ctx context.Context, duration time.Duration) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (m *Messaging) consume(ctx context.Context) error {
	connection, err := amqp.DialConfig(m.rabbitURL, amqp.Config{
		Dial: amqp.DefaultDial(rabbitTimeout),
	})
	if err != nil {
		return err
	}
	defer func() { _ = connection.CloseDeadline(time.Now().Add(rabbitTimeout)) }()
	channel, err := connection.Channel()
	if err != nil {
		return err
	}
	if _, err := channel.QueueDeclare(inboundQueue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := channel.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := channel.Consume(inboundQueue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("RabbitMQ deliveries closed")
			}
			var notification dialogsapi.MessageRequest
			err := json.Unmarshal(delivery.Body, &notification)
			id, invalidID := uuid.Parse(notification.MessageId)
			if err != nil || invalidID != nil || id == uuid.Nil {
				slog.Warn("workflow inbound notification has an invalid message ID")
			} else if err := m.receiveMessage(ctx, id); err != nil {
				slog.Warn("workflow inbound message will be retried", "message_id", id, "error", err)
				pause(ctx, retryDelay)
				if err := delivery.Nack(false, true); err != nil {
					return err
				}
				continue
			}
			if err := delivery.Ack(false); err != nil {
				return err
			}
		}
	}
}

func (m *Messaging) receiveMessage(ctx context.Context, id uuid.UUID) error {
	claim := uuid.NewSHA1(id, []byte("s1-workflow:inbound")).String()
	take := dialogsapi.TakeMessageRequest{MessageId: id.String(), ClaimId: claim}
	var message dialogsapi.MessageDto
	status, err := m.dialogs.request(ctx, http.MethodPost, "/api/dialogs/message/take", take, http.StatusOK, &message)
	if err != nil {
		return fmt.Errorf("take inbound message: %w", err)
	}
	switch status {
	case http.StatusNotFound, http.StatusConflict:
		return nil
	case http.StatusOK:
	default:
		return fmt.Errorf("take inbound message: HTTP %d", status)
	}
	if message.Id != id.String() || message.Direction != dialogsapi.MESSAGEDIRECTION_INBOUND {
		return errors.New("s1-dialogs returned an unexpected inbound message")
	}
	if err := m.applyMessage(ctx, message, claim); err != nil {
		return fmt.Errorf("apply inbound message: %w", err)
	}
	processed := dialogsapi.MessageRequest{MessageId: id.String()}
	status, err = m.dialogs.request(ctx, http.MethodPost, "/api/dialogs/message/processed", processed, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("mark inbound message processed: %w", err)
	}
	if status != http.StatusOK && status != http.StatusNotFound {
		return fmt.Errorf("mark inbound message processed: HTTP %d", status)
	}
	return nil
}

func (m *Messaging) applyMessage(ctx context.Context, message dialogsapi.MessageDto, eventID string) error {
	return pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "INSERT INTO workflow.inbound_messages (id) VALUES ($1) ON CONFLICT DO NOTHING", message.Id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		current, err := scanRun(tx.QueryRow(ctx, `SELECT `+runColumns+`
			FROM workflow.runs r JOIN owners.services s ON s.id = r.service_id
			CROSS JOIN LATERAL (SELECT r.snapshot -> r.current_block_id AS block) b
			WHERE r.dialog_id = $1 AND r.client_id = $2 AND r.status = 'waiting_message' AND NOT s.removed
			  AND (b.block ->> 'type' = 'wait_message'
			       OR (b.block ->> 'type' = 'command' AND b.block -> 'metadata' ->> 'command' = $3))
			ORDER BY (b.block ->> 'type' = 'command') DESC,
				COALESCE((b.block -> 'metadata' ->> 'priority')::numeric, 0) DESC,
				COALESCE(r.updated, r.created) DESC, r.id
			LIMIT 1 FOR UPDATE OF r`, message.DialogId, message.ClientId, message.Text))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		sent := len(current.Data.Messages)
		if err := current.accept(models.WorkflowRunEventRequest{EventId: eventID, Text: message.Text}); err != nil {
			return err
		}
		err = saveProgress(ctx, tx, current, sent, nil)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
}

func enqueueReplies(ctx context.Context, tx pgx.Tx, current *run, sent int) error {
	if current.Recipient.DialogID == "" || sent == len(current.Data.Messages) {
		return nil
	}
	texts := make([]string, 0, len(current.Data.Messages)-sent)
	for _, message := range current.Data.Messages[sent:] {
		texts = append(texts, message["text"].(string))
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO workflow.outbound_messages (run_id, sequence, text)
		SELECT $1, $2::integer + n, t
		FROM unnest($3::text[]) WITH ORDINALITY AS messages(t, n)`, current.ID, sent, texts)
	return err
}

func (m *Messaging) sendReply(ctx context.Context) (bool, error) {
	var sent bool
	err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		var reply dialogsapi.CreateMessageRequest
		var runID uuid.UUID
		var sequence int
		var removed bool
		err := tx.QueryRow(ctx, `
			SELECT o.run_id, o.sequence, r.dialog_id::text, o.text, s.removed
			FROM workflow.outbound_messages o
			JOIN workflow.runs r ON r.id = o.run_id
			JOIN owners.services s ON s.id = r.service_id
			WHERE o.next_attempt <= now() AND NOT EXISTS (
				SELECT 1 FROM workflow.outbound_messages earlier
				WHERE earlier.run_id = o.run_id AND earlier.sequence < o.sequence
			)
			ORDER BY o.next_attempt, o.run_id, o.sequence
			LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).Scan(&runID, &sequence, &reply.DialogId, &reply.Text, &removed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		sent = true
		reply.Direction = dialogsapi.MESSAGEDIRECTION_OUTBOUND
		reply.MessageId = uuid.NewSHA1(runID, []byte("s1-workflow:outbound:"+strconv.Itoa(sequence))).String()

		if !removed {
			status, err := m.dialogs.request(ctx, http.MethodPost, "/api/dialogs/message", reply, http.StatusCreated, nil)
			switch {
			case err == nil && status == http.StatusCreated:
			case err == nil && (status == http.StatusNotFound || status == http.StatusConflict):
				slog.Warn("workflow reply declined by dialogs", "message_id", reply.MessageId, "status", status)
			default:
				slog.Warn("workflow reply will be retried", "message_id", reply.MessageId, "status", status, "error", err)
				_, err = tx.Exec(ctx, `UPDATE workflow.outbound_messages SET next_attempt = now() + $3::integer * interval '1 second'
					WHERE run_id = $1 AND sequence = $2`, runID, sequence, int(sendRetry/time.Second))
				return err
			}
		}
		_, err = tx.Exec(ctx, "DELETE FROM workflow.outbound_messages WHERE run_id = $1 AND sequence = $2", runID, sequence)
		return err
	})
	return sent, err
}
