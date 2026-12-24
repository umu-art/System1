package app

import (
	"log/slog"

	"system1/platform/s1-dialogs/handler"
	"system1/platform/s1-dialogs/service"
)

type handlers struct {
	client  *handler.Client
	dialog  *handler.Dialog
	message *handler.Message
}

func newHandlers(log *slog.Logger, db database, publisher service.Publisher) handlers {
	return handlers{
		client:  handler.NewClient(service.NewClient(db.queries)),
		dialog:  handler.NewDialog(service.NewDialog(db.tx, db.queries)),
		message: handler.NewMessage(service.NewMessage(db.tx, db.queries, publisher, log)),
	}
}
