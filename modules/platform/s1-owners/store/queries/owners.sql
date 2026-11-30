-- name: CreateOwner :one
insert into owners.owners (username, first_name, last_name, email, password_hash)
values (@username, @first_name, @last_name, @email, @password_hash)
returning id, created, username, first_name, last_name, email;

-- name: GetOwner :one
select id, created, username, first_name, last_name, email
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
returning id, created, username, first_name, last_name, email;
