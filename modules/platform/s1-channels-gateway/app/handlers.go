package app

import (
	sharedaccess "system1/platform/internal/access"
	"system1/platform/s1-channels-gateway/access"
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

type handlers struct {
	channel *handler.Channel
	webhook *handler.Webhook
}

func newHandlers(db database, channel *service.Channel, webhook *ingress.Webhook) handlers {
	checker := access.NewChecker(sharedaccess.NewChecker(db.accessQueries), db.queries)
	return handlers{
		channel: handler.NewChannel(checker, channel),
		webhook: handler.NewWebhook(webhook),
	}
}
