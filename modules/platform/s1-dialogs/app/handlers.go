package app

import (
	"log/slog"

	sharedaccess "system1/platform/internal/access"
	"system1/platform/s1-dialogs/access"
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
	checker := access.NewChecker(sharedaccess.NewChecker(db.accessQueries), db.queries)
	client := service.NewClient(db.queries)
	dialog := service.NewDialog(db.tx, db.queries)
	message := service.NewMessage(db.tx, db.queries, publisher, log)
	return handlers{
		client:   handler.NewClient(checker, client),
		dialog:   handler.NewDialog(checker, dialog),
		message:  handler.NewMessage(checker, message),
		internal: handler.NewInternal(client, dialog, message),
	}
}
