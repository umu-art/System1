-- name: CreateOwner :one
insert into owners.owners (first_name, last_name, email)
values (@first_name, @last_name, @email)
returning id, created, first_name, last_name, email;

-- name: GetOwner :one
select id, created, first_name, last_name, email
from owners.owners
where id = @id
  and not removed;

-- name: UpdateOwner :one
update owners.owners
set first_name = @first_name,
    last_name  = @last_name,
    updated    = now()
where id = @id
  and not removed
returning id, created, first_name, last_name, email;

-- name: RemoveOwner :execrows
update owners.owners
set removed = true,
    updated = now()
where id = @id
  and not removed;

-- name: RemoveOwnerServices :exec
update owners.services
set removed = true,
    updated = now()
where owner_id = @owner_id
  and not removed;

-- name: ListOwners :many
select id, created, first_name, last_name, email
from owners.owners
where not removed
  and (@all_owners::boolean or id = @owner_id)
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountOwners :one
select count(*)
from owners.owners
where not removed
  and (@all_owners::boolean or id = @owner_id);

-- name: CanUserSeeOwner :one
select exists (select 1
               from owners.owners
               where id = @owner_id
                 and not removed
                 and (@can_see_all_owners::boolean or id = @user_id));
