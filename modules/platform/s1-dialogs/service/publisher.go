package service

import "context"

type Publisher interface {
	Publish(ctx context.Context, queue, messageID string, body []byte) error
}
