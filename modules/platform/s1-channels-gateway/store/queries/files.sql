-- name: GetFile :one
select kind, name, size
from files.files
where id = @id
  and service_id = @service_id
  and not removed;
