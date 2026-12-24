-- name: GetService :one
select *
from owners.services
where id = @id
  and not removed
  and (@can_see_all_services::boolean or owner_id = @user_id);

-- name: CreateService :one
-- Сервис создаётся только у неудалённого владельца, for share не даёт удалить владельца до конца вставки.
insert into owners.services (owner_id, name, description)
select @owner_id::uuid, @name::varchar, sqlc.narg(description)::text
where exists (select 1
              from owners.owners o
              where o.id = @owner_id
                and not o.removed
                and (@can_see_all_services::boolean or o.id = @user_id)
              for share)
returning *;

-- name: UpdateService :one
update owners.services
set name        = @name,
    description = sqlc.narg(description),
    updated     = now()
where id = @id
  and not removed
  and (@can_see_all_services::boolean or owner_id = @user_id)
returning *;

-- name: RemoveService :execrows
update owners.services
set removed = true,
    updated = now()
where id = @id
  and not removed
  and (@can_see_all_services::boolean or owner_id = @user_id);

-- name: CanUserSeeOwnerServices :one
select exists (select 1
               from owners.owners
               where id = @owner_id
                 and not removed
                 and (@can_see_all_services::boolean or id = @user_id));

-- name: ListServices :many
select *
from owners.services
where not removed
  and (@can_see_all_services::boolean or owner_id = @user_id)
  and (sqlc.narg(owner_id)::uuid is null or owner_id = sqlc.narg(owner_id))
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountServices :one
select count(*)
from owners.services
where not removed
  and (@can_see_all_services::boolean or owner_id = @user_id)
  and (sqlc.narg(owner_id)::uuid is null or owner_id = sqlc.narg(owner_id));
