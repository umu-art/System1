-- name: GetService :one
select *
from owners.services
where id = @id
  and not removed;
