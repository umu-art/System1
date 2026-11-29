package service

import "context"

// Publisher отправляет сообщения в очереди RabbitMQ.
type Publisher interface {
	Publish(ctx context.Context, queue string, body []byte) error
}
