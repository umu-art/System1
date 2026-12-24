-- name: GetUserRole :one
select role
from owners.owners
where id = @id
  and not removed;
