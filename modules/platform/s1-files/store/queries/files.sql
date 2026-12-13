-- name: ServiceExists :one
select exists(select 1 from owners.services where id = @id and not removed);

-- name: DialogExists :one
select exists(select 1
              from dialogs.dialogs
              where id = @id
                and service_id = @service_id
                and not removed);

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

-- name: ListDialogFiles :many
select *
from files.files
where dialog_id = @dialog_id
  and service_id = @service_id
  and not removed
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountDialogFiles :one
select count(*)
from files.files
where dialog_id = @dialog_id
  and service_id = @service_id
  and not removed;

-- name: ListServiceFiles :many
select *
from files.files
where service_id = @service_id
  and dialog_id is null
  and not removed
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountServiceFiles :one
select count(*)
from files.files
where service_id = @service_id
  and dialog_id is null
  and not removed;

-- name: ListFiles :many
select *
from files.files
where not removed
  and (dialog_id is not null) = @dialog_files::boolean
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
  and (sqlc.narg(kind)::varchar is null or kind = sqlc.narg(kind))
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountFiles :one
select count(*)
from files.files
where not removed
  and (dialog_id is not null) = @dialog_files::boolean
  and (sqlc.narg(service_id)::uuid is null or service_id = sqlc.narg(service_id))
  and (sqlc.narg(kind)::varchar is null or kind = sqlc.narg(kind));
