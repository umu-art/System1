-- name: CreateInbox :execrows
insert into channels_gateway.inbox (channel_id, external_chat_id, dedup_key, payload)
values (@channel_id, @external_chat_id, @dedup_key, @payload)
on conflict (channel_id, dedup_key) do nothing;

-- name: ClaimInbox :one
with next as (select i.id
              from channels_gateway.inbox i
              where i.processed_at is null
                and not i.failed
                and greatest(i.next_try_at, i.locked_until) <= now()
                and not exists (select 1
                                from channels_gateway.inbox e
                                where e.channel_id = i.channel_id
                                  and e.external_chat_id = i.external_chat_id
                                  and e.processed_at is null
                                  and not e.failed
                                  and e.id < i.id)
              order by i.id
              limit 1 for update skip locked)
update channels_gateway.inbox
set locked_until = now() + make_interval(secs => @lease_seconds::float8)
from next
where inbox.id = next.id
returning inbox.id, inbox.channel_id, inbox.external_chat_id, inbox.payload, inbox.attempts;

-- name: NextInboxTryAt :one
select greatest(i.next_try_at, i.locked_until)::pg_catalog.timestamptz as try_at
from channels_gateway.inbox i
where i.processed_at is null
  and not i.failed
  and not exists (select 1
                  from channels_gateway.inbox e
                  where e.channel_id = i.channel_id
                    and e.external_chat_id = i.external_chat_id
                    and e.processed_at is null
                    and not e.failed
                    and e.id < i.id)
order by try_at
limit 1;

-- name: CompleteInbox :exec
update channels_gateway.inbox
set processed_at = now(),
    locked_until = null
where id = @id;

-- name: RetryInbox :exec
update channels_gateway.inbox
set attempts     = attempts + 1,
    next_try_at  = now() + make_interval(secs => @delay_seconds::float8),
    locked_until = null
where id = @id;

-- name: FailInbox :exec
update channels_gateway.inbox
set failed       = true,
    locked_until = null
where id = @id;

-- name: ReleaseInbox :exec
update channels_gateway.inbox
set locked_until = null
where id = @id;

-- name: DeleteProcessedInbox :execrows
delete
from channels_gateway.inbox
where processed_at < now() - make_interval(secs => @keep_seconds::float8);
