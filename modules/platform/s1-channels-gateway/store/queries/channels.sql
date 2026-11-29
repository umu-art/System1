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

-- name: ServiceExists :one
select exists(select 1 from owners.services where id = @id and not removed);

-- name: BotConnected :one
select exists(select 1
              from channels_gateway.channels
              where platform = @platform
                and external_bot_id = @external_bot_id
                and not removed);

-- name: CreateChannel :one
insert into channels_gateway.channels (service_id, platform, token, external_bot_id, bot_username)
values (@service_id, @platform, @token, @external_bot_id, @bot_username)
returning id,
    created,
    updated,
    service_id,
    platform,
    external_bot_id,
    bot_username,
    status;
