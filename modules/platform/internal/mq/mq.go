package mq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	QueueInbound  = "s1.dialogs.inbound"
	QueueOutbound = "s1.dialogs.outbound"

	reconnectDelay = 5 * time.Second
)

// ErrNotConnected — соединения с RabbitMQ сейчас нет, оно восстанавливается в фоне.
var ErrNotConnected = errors.New("rabbitmq: not connected")

// InboundMessage — сообщение клиента в s1.dialogs.inbound, движок по ID забирает его через message/take.
type InboundMessage struct {
	MessageID string `json:"messageId"`
}

// OutboundMessage — ответ клиенту в s1.dialogs.outbound, шлюз отправляет его на платформу.
type OutboundMessage struct {
	MessageID string `json:"messageId"`
	DialogID  string `json:"dialogId"`
	Text      string `json:"text"`
}

// Conn держит соединение с RabbitMQ и восстанавливает его после разрыва.
type Conn struct {
	url    string
	queues []string
	log    *slog.Logger

	mu   sync.Mutex
	conn *amqp.Connection
	ch   *amqp.Channel
}

// New создаёт соединение, которое подключится и объявит очереди queues после вызова Run.
func New(url string, log *slog.Logger, queues ...string) *Conn {
	return &Conn{url: url, queues: queues, log: log}
}

// Run подключается к RabbitMQ и переподключается после разрыва, пока не отменён ctx.
func (c *Conn) Run(ctx context.Context) error {
	for {
		closed, err := c.connect()
		if err != nil {
			c.log.Warn("rabbitmq connect failed", slog.String("exception.message", err.Error()))
		} else {
			c.log.Info("rabbitmq connected")
			select {
			case <-ctx.Done():
				c.disconnect()
				return nil
			case err := <-closed:
				c.disconnect()
				c.log.Warn("rabbitmq connection lost", slog.String("exception.message", fmt.Sprint(err)))
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(reconnectDelay):
		}
	}
}

// Publish отправляет persistent-сообщение в очередь и ждёт подтверждения RabbitMQ.
func (c *Conn) Publish(ctx context.Context, queue string, body []byte) error {
	c.mu.Lock()
	ch := c.ch
	c.mu.Unlock()
	if ch == nil {
		return ErrNotConnected
	}
	confirm, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", queue, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish to %s: %w", queue, err)
	}
	ok, err := confirm.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("publish to %s: wait confirm: %w", queue, err)
	}
	if !ok {
		return fmt.Errorf("publish to %s: rabbitmq nacked", queue)
	}
	return nil
}

// Delivery — сообщение из очереди, его нужно подтвердить или вернуть в очередь.
type Delivery interface {
	Body() []byte
	Ack() error
	Requeue() error
}

type delivery struct {
	d amqp.Delivery
}

func (d delivery) Body() []byte   { return d.d.Body }
func (d delivery) Ack() error     { return d.d.Ack(false) }
func (d delivery) Requeue() error { return d.d.Nack(false, true) }

// Consume передаёт сообщения очереди в handle, неподтверждённых не больше prefetch, и работает, пока не отменён ctx или не оборвался канал.
// После выхода неподтверждённые сообщения RabbitMQ вернёт в очередь.
func (c *Conn) Consume(ctx context.Context, queue string, prefetch int, handle func(Delivery)) error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return ErrNotConnected
	}
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("consume %s: open channel: %w", queue, err)
	}
	defer func() { _ = ch.Close() }()
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return fmt.Errorf("consume %s: set prefetch: %w", queue, err)
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %s: %w", queue, err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("consume %s: channel closed", queue)
			}
			handle(delivery{d})
		}
	}
}

// connect открывает соединение и канал с подтверждениями, объявляет очереди и возвращает канал, который сообщит о разрыве.
func (c *Conn) connect() (<-chan *amqp.Error, error) {
	conn, err := amqp.Dial(c.url)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open channel: %w", err)
	}
	if err := ch.Confirm(false); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("enable confirms: %w", err)
	}
	for _, q := range c.queues {
		if _, err := ch.QueueDeclare(q, true, false, false, false, nil); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("declare queue %s: %w", q, err)
		}
	}

	closed := make(chan *amqp.Error, 1)
	connClosed := conn.NotifyClose(make(chan *amqp.Error, 1))
	chClosed := ch.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		select {
		case err := <-connClosed:
			closed <- err
		case err := <-chClosed:
			closed <- err
		}
	}()

	c.mu.Lock()
	c.conn, c.ch = conn, ch
	c.mu.Unlock()
	return closed, nil
}

func (c *Conn) disconnect() {
	c.mu.Lock()
	conn := c.conn
	c.conn, c.ch = nil, nil
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}
