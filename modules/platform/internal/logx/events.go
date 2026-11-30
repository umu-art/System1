package logx

// События пути сообщения, они пишутся на уровне debug.
const (
	EventInboundReceived  = "inbound received"
	EventInboundIgnored   = "inbound ignored"
	EventMessageCreated   = "message created"
	EventMessagePublished = "message published"
	EventMessageConsumed  = "message consumed"
	EventMessageTaken     = "message taken"
	EventMessageProcessed = "message processed"
	EventReplySent        = "reply sent"
	EventDeliveryReported = "delivery reported"
	EventDeliveryUpdated  = "delivery updated"
	EventHTTPClientCall   = "http client call"
)
