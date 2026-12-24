package app

import (
	"system1/platform/s1-channels-gateway/handler"
	"system1/platform/s1-channels-gateway/ingress"
	"system1/platform/s1-channels-gateway/service"
)

type handlers struct {
	channel *handler.Channel
	webhook *handler.Webhook
}

func newHandlers(channel *service.Channel, webhook *ingress.Webhook) handlers {
	return handlers{
		channel: handler.NewChannel(channel),
		webhook: handler.NewWebhook(webhook),
	}
}
