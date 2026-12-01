-- name: GetServiceClient :one
select c.id as client_id,
       sc.service_id,
       c.display_name,
       c.language,
       c.phone,
       c.email,
       sc.blocked,
       sc.restricted,
       sc.created
from dialogs.service_clients sc
         join dialogs.clients c on c.id = sc.client_id
where sc.client_id = @client_id
  and sc.service_id = @service_id;

-- name: CreateClient :one
insert into dialogs.clients (display_name, language, phone, email)
values (@display_name, sqlc.narg(language), sqlc.narg(phone), sqlc.narg(email))
returning *;

-- name: ListServiceClients :many
select c.id as client_id,
       sc.service_id,
       c.display_name,
       c.language,
       c.phone,
       c.email,
       sc.blocked,
       sc.restricted,
       sc.created
from dialogs.service_clients sc
         join dialogs.clients c on c.id = sc.client_id
where sc.service_id = @service_id
  and (sqlc.narg(blocked)::boolean is null or sc.blocked = sqlc.narg(blocked))
  and (sqlc.narg(restricted)::boolean is null or sc.restricted = sqlc.narg(restricted))
order by sc.created desc, sc.client_id desc
limit @size::int offset @skip::bigint;

-- name: CountServiceClients :one
select count(*)
from dialogs.service_clients sc
where sc.service_id = @service_id
  and (sqlc.narg(blocked)::boolean is null or sc.blocked = sqlc.narg(blocked))
  and (sqlc.narg(restricted)::boolean is null or sc.restricted = sqlc.narg(restricted));

-- name: UpdateClient :one
update dialogs.clients
set display_name = @display_name,
    language     = sqlc.narg(language),
    phone        = sqlc.narg(phone),
    email        = sqlc.narg(email),
    updated      = now()
where id = @id
returning *;

-- name: SetServiceClientBlocked :execrows
update dialogs.service_clients
set blocked = @blocked,
    updated = now()
where service_id = @service_id
  and client_id = @client_id;
