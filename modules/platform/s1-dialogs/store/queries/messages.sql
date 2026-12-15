-- name: LockDialog :one
select *
from dialogs.dialogs
where id = @id
  and not removed
    for update;

-- name: GetParticipantStatus :one
select sc.blocked, sc.restricted
from dialogs.dialog_clients dc
         join dialogs.service_clients sc on sc.client_id = dc.client_id and sc.service_id = @service_id
where dc.dialog_id = @dialog_id
  and dc.client_id = @client_id
  and not dc.removed;

-- name: FindInboundMessage :one
select *
from dialogs.messages
where dialog_id = @dialog_id
  and external_id = @external_id
  and direction = 'inbound';

-- name: CreateMessage :one
insert into dialogs.messages (dialog_id, client_id, direction, text, file_ids, buttons, external_id, sent_at,
                              delivery_status, processing_status)
values (@dialog_id, sqlc.narg(client_id), @direction, sqlc.narg(text), @file_ids, sqlc.narg(buttons),
        sqlc.narg(external_id), sqlc.narg(sent_at), sqlc.narg(delivery_status), sqlc.narg(processing_status))
returning *;

-- name: TouchDialogLastMessage :exec
update dialogs.dialogs
set last_message_at = now(),
    updated         = now()
where id = @id;

-- name: LockInboundMessage :one
select m.*
from dialogs.messages m
where m.id = @id
  and m.direction = 'inbound'
  and exists (select 1 from dialogs.dialogs d where d.id = m.dialog_id and not d.removed)
    for update of m;

-- name: GetSenderStatus :one
select sc.blocked, sc.restricted, d.status as dialog_status, d.service_id
from dialogs.dialogs d
         join dialogs.service_clients sc on sc.service_id = d.service_id and sc.client_id = @client_id
where d.id = @dialog_id;

-- name: HasEarlierUnprocessedMessage :one
select exists (select 1
               from dialogs.messages m
                        join dialogs.messages e on e.dialog_id = m.dialog_id and e.client_id = m.client_id
               where m.id = @id
                 and e.direction = 'inbound'
                 and e.processing_status in ('pending', 'processing')
                 and (e.created, e.id) < (m.created, m.id));

-- name: SetMessageProcessing :one
update dialogs.messages
set processing_status = 'processing',
    taken_at          = now(),
    updated           = now()
where id = @id
returning *;

-- name: SetMessageProcessed :exec
update dialogs.messages
set processing_status = 'processed',
    updated           = now()
where id = @id;

-- name: MarkInboundMessageProcessed :execrows
update dialogs.messages
set processing_status = 'processed',
    updated           = case when processing_status = 'processed' then updated else now() end
where id = @id
  and direction = 'inbound';

-- name: SetMessageDelivery :execrows
update dialogs.messages
set delivery_status = @delivery_status,
    external_id     = sqlc.narg(external_id),
    updated         = now()
where id = @id
  and direction = 'outbound';

-- name: GetMessage :one
select m.*
from dialogs.messages m
         join dialogs.dialogs d on d.id = m.dialog_id
where m.id = @id
  and d.service_id = @service_id
  and not d.removed;

-- name: ListMessages :many
select m.*
from dialogs.messages m
         join dialogs.dialogs d on d.id = m.dialog_id
where d.service_id = @service_id
  and not d.removed
  and (sqlc.narg(dialog_id)::uuid is null or m.dialog_id = sqlc.narg(dialog_id))
order by m.created desc, m.id desc
limit @size::int offset @skip::bigint;

-- name: CountMessages :one
select count(*)
from dialogs.messages m
         join dialogs.dialogs d on d.id = m.dialog_id
where d.service_id = @service_id
  and not d.removed
  and (sqlc.narg(dialog_id)::uuid is null or m.dialog_id = sqlc.narg(dialog_id));

-- name: HasUnservedParticipant :one
select exists(select 1
              from dialogs.dialog_clients dc
                       join dialogs.service_clients sc on sc.client_id = dc.client_id and sc.service_id = @service_id
              where dc.dialog_id = @dialog_id
                and not dc.removed
                and (sc.blocked or sc.restricted));
