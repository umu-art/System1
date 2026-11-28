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
insert into dialogs.messages (dialog_id, client_id, direction, text, external_id, sent_at, delivery_status,
                              processing_status)
values (@dialog_id, sqlc.narg(client_id), @direction, @text, sqlc.narg(external_id), sqlc.narg(sent_at),
        sqlc.narg(delivery_status), sqlc.narg(processing_status))
returning *;

-- name: TouchDialogLastMessage :exec
update dialogs.dialogs
set last_message_at = now(),
    updated         = now()
where id = @id;
