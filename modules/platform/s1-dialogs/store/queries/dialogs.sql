-- name: ClientExists :one
select exists(select 1 from dialogs.clients where id = @id);

-- name: ServiceExists :one
select exists(select 1 from owners.services where id = @id and not removed);

-- name: CreateServiceClient :exec
insert into dialogs.service_clients (service_id, client_id)
values (@service_id, @client_id)
on conflict (service_id, client_id) do nothing;

-- name: LockServiceClient :one
select *
from dialogs.service_clients
where service_id = @service_id
  and client_id = @client_id
    for update;

-- name: FindPrivateDialog :one
select d.*
from dialogs.dialogs d
         join dialogs.dialog_clients dc on dc.dialog_id = d.id
where d.service_id = @service_id
  and dc.client_id = @client_id
  and d.type = 'private'
  and not d.removed
  and not dc.removed
order by d.created desc
limit 1;

-- name: CreateDialog :one
insert into dialogs.dialogs (service_id, type)
values (@service_id, @type)
returning *;

-- name: AddDialogClient :exec
insert into dialogs.dialog_clients (dialog_id, client_id)
values (@dialog_id, @client_id);

-- name: ListDialogClientIDs :many
select client_id
from dialogs.dialog_clients
where dialog_id = @dialog_id
  and not removed
order by created, client_id;

-- name: RemoveDialogs :exec
update dialogs.dialogs
set removed = true,
    updated = now()
where id = any (@ids::uuid[])
  and not removed;

-- name: GetDialogByID :one
select *
from dialogs.dialogs
where id = @id
  and not removed;

-- name: GetDialog :one
select *
from dialogs.dialogs
where id = @id
  and service_id = @service_id
  and not removed;

-- name: HasBlockedOrRestrictedClients :one
select coalesce(bool_or(sc.blocked), false)::boolean    as has_blocked_client,
       coalesce(bool_or(sc.restricted), false)::boolean as has_restricted_client
from dialogs.dialog_clients dc
         join dialogs.service_clients sc on sc.client_id = dc.client_id and sc.service_id = @service_id
where dc.dialog_id = @dialog_id
  and not dc.removed;

-- name: ListDialogs :many
with page as (select d.*
              from dialogs.dialogs d
              where d.service_id = @service_id
                and not d.removed
                and (sqlc.narg(status)::varchar is null or d.status = sqlc.narg(status))
                and (sqlc.narg(client_id)::uuid is null or exists(select 1
                                                                   from dialogs.dialog_clients dc
                                                                   where dc.dialog_id = d.id
                                                                     and dc.client_id = sqlc.narg(client_id)
                                                                     and not dc.removed))
              order by d.last_message_at desc nulls last, d.created desc, d.id desc
              limit @size::int offset @skip::bigint)
select p.*,
       array(select dc.client_id
             from dialogs.dialog_clients dc
             where dc.dialog_id = p.id
               and not dc.removed
             order by dc.created, dc.client_id)::uuid[] as client_ids,
       state.has_blocked_client,
       state.has_restricted_client
from page p
         cross join lateral (select coalesce(bool_or(sc.blocked), false)::boolean    as has_blocked_client,
                                    coalesce(bool_or(sc.restricted), false)::boolean as has_restricted_client
                             from dialogs.dialog_clients dc
                                      join dialogs.service_clients sc
                                           on sc.client_id = dc.client_id and sc.service_id = p.service_id
                             where dc.dialog_id = p.id
                               and not dc.removed) state
order by p.last_message_at desc nulls last, p.created desc, p.id desc;

-- name: CountDialogs :one
select count(*)
from dialogs.dialogs d
where d.service_id = @service_id
  and not d.removed
  and (sqlc.narg(status)::varchar is null or d.status = sqlc.narg(status))
  and (sqlc.narg(client_id)::uuid is null or exists(select 1
                                                     from dialogs.dialog_clients dc
                                                     where dc.dialog_id = d.id
                                                       and dc.client_id = sqlc.narg(client_id)
                                                       and not dc.removed));

-- name: RemoveDialog :execrows
update dialogs.dialogs
set removed = true,
    updated = now()
where id = @id
  and service_id = @service_id
  and not removed;

-- name: SetDialogStatus :execrows
update dialogs.dialogs
set status  = @status,
    updated = now()
where id = @id
  and not removed;
