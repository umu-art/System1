package channels

import "github.com/google/uuid"

const WebhookPath = "/api/channels-gateway/webhook"

func WebhookURL(publicDomain string, id uuid.UUID) string {
	return "https://" + publicDomain + WebhookPath + "?channelId=" + id.String()
}
