package app

import (
	"system1/platform/s1-files/handler"
	"system1/platform/s1-files/service"
)

type handlers struct {
	file        *handler.File
	serviceFile *handler.ServiceFile
	dialogFile  *handler.DialogFile
	internal    *handler.Internal
}

func newHandlers(cfg Config, db database, storage service.Storage, source service.Source) handlers {
	limiter := service.NewLimiter(cfg.MaxUploads, cfg.UploadQueueTimeout)
	files := service.NewFile(db.queries, storage, limiter, cfg.StreamTimeout, source)
	return handlers{
		file:        handler.NewFile(files),
		serviceFile: handler.NewServiceFile(files),
		dialogFile:  handler.NewDialogFile(files),
		internal:    handler.NewInternal(files),
	}
}
