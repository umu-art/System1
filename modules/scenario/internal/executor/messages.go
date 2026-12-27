package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"golang.org/x/sync/errgroup"

	dialogsapi "s1_dialogs_api/models"
	"system1/scenario/internal/workflowhttp"
)

const (
	defaultInboundQueue = "s1.dialogs.inbound"
	retryDelay          = time.Second
	sendRetry           = 5 * time.Second
	rabbitTimeout       = 5 * time.Second
)

type Messaging struct {
	db           *pgxpool.Pool
	dialogs      dialogsClient
	rabbitURL    string
	inboundQueue string
}

func NewMessaging(db *pgxpool.Pool, dialogsURL, rabbitURL string) (*Messaging, error) {
	dialogs, err := newDialogsClient(dialogsURL)
	if err != nil {
		return nil, err
	}
	if _, err := amqp.ParseURI(rabbitURL); err != nil || rabbitURL == "" {
		return nil, errors.New("RABBITMQ_URL must be an AMQP(S) URL")
	}
	return &Messaging{
		db:           db,
		dialogs:      dialogs,
		rabbitURL:    rabbitURL,
		inboundQueue: workflowhttp.Env("RABBITMQ_INBOUND_QUEUE", defaultInboundQueue),
	}, nil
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
	if _, err := channel.QueueDeclare(m.inboundQueue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := channel.Qos(1, 0, false); err != nil {
		return err
	}
	if err := channel.Confirm(false); err != nil {
		return err
	}
	deliveries, err := channel.Consume(m.inboundQueue, "", false, false, false, false, nil)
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
				if ctx.Err() != nil {
					return nil
				}
				if err := retryInbound(ctx, channel, m.inboundQueue, delivery.Body); err != nil {
					return err
				}
			}
			if err := delivery.Ack(false); err != nil {
				return err
			}
		}
	}
}

// RabbitMQ может вернуть nack в начало очереди: при HTTP 423 сначала должна пройти более ранняя реплика.
func retryInbound(ctx context.Context, channel *amqp.Channel, queue string, body []byte) error {
	confirm, err := channel.PublishWithDeferredConfirmWithContext(ctx, "", queue, false, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body,
	})
	if err != nil {
		return err
	}
	if ok, err := confirm.WaitContext(ctx); err != nil {
		return err
	} else if !ok {
		return errors.New("RabbitMQ did not confirm the workflow retry")
	}
	return nil
}

func (m *Messaging) receiveMessage(ctx context.Context, id uuid.UUID) error {
	eventID := uuid.NewSHA1(id, []byte("s1-workflow:inbound")).String()
	take := dialogsapi.MessageRequest{MessageId: id.String()}
	var message dialogsapi.MessageDto
	status, err := m.dialogs.request(ctx, http.MethodPost, "/internal/dialogs/message/take", take, http.StatusOK, &message)
	if err != nil {
		return fmt.Errorf("take inbound message: %w", err)
	}
	switch status {
	case http.StatusNotFound:
		return nil
	case http.StatusConflict:
		var applied bool
		err := m.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM workflow.inbound_messages WHERE id = $1)", id).Scan(&applied)
		if err != nil || !applied {
			return err
		}
	case http.StatusOK:
		if message.Id != id.String() || message.Direction != dialogsapi.MESSAGEDIRECTION_INBOUND {
			return errors.New("s1-dialogs returned an unexpected inbound message")
		}
		serviceID, err := uuid.Parse(message.ServiceId)
		if err != nil {
			return errors.New("s1-dialogs returned an invalid inbound serviceId")
		}
		// take выдаёт текст один раз. При временной ошибке БД повторяем с полученным сообщением.
		for {
			if err := m.applyMessage(ctx, message, serviceID.String(), eventID); err == nil {
				break
			} else {
				slog.Warn("workflow could not save inbound message", "message_id", id, "error", err)
			}
			pause(ctx, retryDelay)
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	default:
		return fmt.Errorf("take inbound message: HTTP %d", status)
	}
	processed := dialogsapi.MessageRequest{MessageId: id.String()}
	status, err = m.dialogs.request(ctx, http.MethodPost, "/internal/dialogs/message/processed", processed, http.StatusOK, nil)
	if err != nil {
		return fmt.Errorf("mark inbound message processed: %w", err)
	}
	if status != http.StatusOK && status != http.StatusNotFound {
		return fmt.Errorf("mark inbound message processed: HTTP %d", status)
	}
	return nil
}

func (m *Messaging) applyMessage(ctx context.Context, message dialogsapi.MessageDto, serviceID, eventID string) error {
	member, err := hasParticipant(ctx, m.db, serviceID, participant{DialogID: message.DialogId, ClientID: message.ClientId})
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "INSERT INTO workflow.inbound_messages (id) VALUES ($1) ON CONFLICT DO NOTHING", message.Id)
		if err != nil || tag.RowsAffected() == 0 || !member {
			return err
		}
		current, err := routeMessage(withCredentialDB(ctx, tx), tx, message, serviceID, eventID)
		if errors.Is(err, pgx.ErrNoRows) || current == nil && err == nil {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE workflow.inbound_messages SET run_id = $2 WHERE id = $1", message.Id, current.ID)
		return err
	})
}

func enqueueReplies(ctx context.Context, tx pgx.Tx, current *run, sent int) error {
	if current.Recipient.DialogID == "" || sent == len(current.Data.Messages) {
		return nil
	}
	texts := make([]string, 0, len(current.Data.Messages)-sent)
	for _, message := range current.Data.Messages[sent:] {
		texts = append(texts, message.Text)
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
		var serviceID string
		err := tx.QueryRow(ctx, `
			SELECT o.run_id, o.sequence, r.dialog_id::text, o.text, s.removed, r.service_id::text,
			       r.state -> 'messages' -> (o.sequence - 1) -> 'fileIds',
			       r.state -> 'messages' -> (o.sequence - 1) -> 'buttons'
			FROM workflow.outbound_messages o
			JOIN workflow.runs r ON r.id = o.run_id
			JOIN owners.services s ON s.id = r.service_id
			WHERE o.next_attempt <= now() AND NOT EXISTS (
				SELECT 1 FROM workflow.outbound_messages earlier
				WHERE earlier.run_id = o.run_id AND earlier.sequence < o.sequence
			)
			ORDER BY o.next_attempt, o.run_id, o.sequence
			LIMIT 1 FOR NO KEY UPDATE OF r, o SKIP LOCKED`).Scan(&runID, &sequence, &reply.DialogId, &reply.Text, &removed, &serviceID, &reply.FileIds, &reply.Buttons)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		sent = true
		reply.Direction = dialogsapi.MESSAGEDIRECTION_OUTBOUND

		allowed := true
		if !removed && len(reply.FileIds) != 0 {
			err = tx.QueryRow(ctx, `SELECT NOT EXISTS (
				SELECT FROM unnest($1::uuid[]) AS requested(id)
				WHERE NOT EXISTS (
					SELECT FROM files.files f WHERE f.id = requested.id AND NOT f.removed
					  AND f.service_id = $2 AND (f.dialog_id IS NULL OR f.dialog_id = $3)
				)
			)`, reply.FileIds, serviceID, reply.DialogId).Scan(&allowed)
			if err != nil {
				return err
			}
		}

		dialogsStatus := "rejected"
		if removed {
			slog.Warn("workflow reply discarded for a removed service", "run_id", runID, "sequence", sequence)
		} else if !allowed {
			slog.Warn("workflow reply discarded for an inaccessible file", "run_id", runID, "sequence", sequence)
		} else {
			status, err := m.dialogs.request(ctx, http.MethodPost, "/internal/dialogs/message", reply, http.StatusCreated, nil)
			switch {
			case err == nil && status == http.StatusCreated:
				dialogsStatus = "accepted"
			case err == nil && (status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict):
				slog.Warn("workflow reply declined by dialogs", "run_id", runID, "sequence", sequence, "status", status)
			default:
				slog.Warn("workflow reply will be retried", "run_id", runID, "sequence", sequence, "status", status, "error", err)
				_, err = tx.Exec(ctx, `UPDATE workflow.outbound_messages SET next_attempt = now() + $3::integer * interval '1 second'
					WHERE run_id = $1 AND sequence = $2`, runID, sequence, int(sendRetry/time.Second))
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE workflow.runs
			SET state = jsonb_set(state, ARRAY['messages', ($2::integer - 1)::text, 'dialogsStatus'], to_jsonb($3::text))
			WHERE id = $1`, runID, sequence, dialogsStatus)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM workflow.outbound_messages WHERE run_id = $1 AND sequence = $2", runID, sequence)
		return err
	})
	return sent, err
}
