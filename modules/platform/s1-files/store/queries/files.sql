-- name: InsertFile :one
insert into files.files (id, name, service_id, dialog_id, kind, mime_type, size)
values (@id, sqlc.narg(name), @service_id, sqlc.narg(dialog_id), @kind, @mime_type, @size)
returning *;

-- name: GetFile :one
select *
from files.files
where id = @id
  and service_id = @service_id
  and not removed;

-- name: RemoveFile :execrows
update files.files
set removed = true,
    updated = now()
where id = @id
  and service_id = @service_id
  and not removed;
