-- name: GetChannel :one
select id,
       created,
       updated,
       service_id,
       platform,
       external_bot_id,
       bot_username,
       status
from channels_gateway.channels
where id = @id
  and not removed;

-- name: GetChannelServiceID :one
select service_id
from channels_gateway.channels
where id = @id
  and not removed;

-- name: ListChannels :many
select id,
       created,
       updated,
       service_id,
       platform,
       external_bot_id,
       bot_username,
       status
from channels_gateway.channels
where service_id = @service_id
  and not removed
  and (sqlc.narg('status')::varchar is null or status = sqlc.narg('status'))
order by created desc, id desc
limit @size::int offset @skip::bigint;

-- name: CountChannels :one
select count(*)
from channels_gateway.channels
where service_id = @service_id
  and not removed
  and (sqlc.narg('status')::varchar is null or status = sqlc.narg('status'));

-- name: BotConnected :one
select exists(select 1
              from channels_gateway.channels
              where platform = @platform
                and external_bot_id = @external_bot_id
                and not removed);

-- name: CreateChannel :one
insert into channels_gateway.channels (service_id, platform, token, secret, external_bot_id, bot_username)
values (@service_id, @platform, @token, @secret, @external_bot_id, @bot_username)
returning id,
    created,
    updated,
    service_id,
    platform,
    external_bot_id,
    bot_username,
    status;

-- name: UpdateChannelToken :one
update channels_gateway.channels
set token        = @token,
    bot_username = @bot_username,
    status       = 'active',
    updated      = now()
where id = @id
  and not removed
returning id,
    created,
    updated,
    service_id,
    platform,
    external_bot_id,
    bot_username,
    status;

-- name: GetChannelBot :one
select platform, external_bot_id, token, secret
from channels_gateway.channels
where id = @id
  and not removed;

-- name: ListChannelDialogIDs :many
select distinct dialog_id::uuid
from channels_gateway.channel_bindings
where channel_id = @channel_id
  and dialog_id is not null;

-- name: ListRemovedServiceChannelIDs :many
select c.id
from channels_gateway.channels c
         join owners.services s on s.id = c.service_id
where s.removed
  and not c.removed;

-- name: RemoveChannel :execrows
update channels_gateway.channels
set removed = true,
    token   = null,
    updated = now()
where id = @id
  and not removed;

-- name: GetWebhookChannel :one
select c.platform, c.secret
from channels_gateway.channels c
         join owners.services s on s.id = c.service_id
where c.id = @id
  and not c.removed
  and not s.removed;

-- name: GetBotChannel :one
select c.service_id, c.platform, c.token, c.status = 'active' as active
from channels_gateway.channels c
         join owners.services s on s.id = c.service_id
where c.id = @id
  and not c.removed
  and not s.removed;

-- name: DisableChannel :exec
update channels_gateway.channels
set status  = 'disabled',
    updated = now()
where id = @id
  and token = @token
  and not removed;

-- name: ListWebhookChannels :many
select c.id, c.platform, c.token, c.secret
from channels_gateway.channels c
         join owners.services s on s.id = c.service_id
where c.platform = any (@platforms::varchar[])
  and c.status = 'active'
  and not c.removed
  and not s.removed;
