package app

import (
	"log/slog"

	"system1/platform/s1-dialogs/handler"
	"system1/platform/s1-dialogs/service"
)

type handlers struct {
	client   *handler.Client
	dialog   *handler.Dialog
	message  *handler.Message
	internal *handler.Internal
}

func newHandlers(log *slog.Logger, db database, publisher service.Publisher) handlers {
	client := service.NewClient(db.queries)
	dialog := service.NewDialog(db.tx, db.queries)
	message := service.NewMessage(db.tx, db.queries, publisher, log)
	return handlers{
		client:   handler.NewClient(client),
		dialog:   handler.NewDialog(dialog),
		message:  handler.NewMessage(message),
		internal: handler.NewInternal(client, dialog, message),
	}
}
