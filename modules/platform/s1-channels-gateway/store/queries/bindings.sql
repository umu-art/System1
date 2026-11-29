-- name: CreateBinding :exec
insert into channels_gateway.channel_bindings (channel_id, external_chat_id, external_user_id)
values (@channel_id, @external_chat_id, @external_user_id)
on conflict (channel_id, external_chat_id, external_user_id) do nothing;

-- name: GetBinding :one
select id, client_id, dialog_id
from channels_gateway.channel_bindings
where channel_id = @channel_id
  and external_chat_id = @external_chat_id
  and external_user_id = @external_user_id;

-- name: SetBindingClient :exec
update channels_gateway.channel_bindings
set client_id = @client_id::uuid,
    updated   = now()
where id = @id;

-- name: SetBindingDialog :exec
update channels_gateway.channel_bindings
set dialog_id = @dialog_id::uuid,
    updated   = now()
where id = @id;

-- name: ClearBindingDialog :exec
update channels_gateway.channel_bindings
set dialog_id = null,
    updated   = now()
where id = @id
  and dialog_id = @dialog_id::uuid;

-- name: GetDialogChat :one
select channel_id, external_chat_id
from channels_gateway.channel_bindings
where dialog_id = @dialog_id
limit 1;
