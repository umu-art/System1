-- name: InsertFile :one
insert into files.files (id, name, service_id, dialog_id, kind, mime_type, size)
values (@id, sqlc.narg(name), @service_id, sqlc.narg(dialog_id), @kind, @mime_type, @size)
returning *;
