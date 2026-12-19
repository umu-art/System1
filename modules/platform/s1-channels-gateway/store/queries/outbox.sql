-- name: CreateOutbox :execrows
insert into channels_gateway.outbox (message_id, channel_id, external_chat_id, payload)
values (@message_id, @channel_id, @external_chat_id, @payload)
on conflict (message_id) do nothing;

-- name: ClaimOutbox :one
with next as (select o.id, (o.locked_until is not null)::boolean as reclaimed
              from channels_gateway.outbox o
              where o.processed_at is null
                and not o.failed
                and greatest(o.next_try_at, o.locked_until) <= now()
                and not exists (select 1
                                from channels_gateway.outbox e
                                where e.channel_id = o.channel_id
                                  and e.external_chat_id = o.external_chat_id
                                  and e.processed_at is null
                                  and not e.failed
                                  and e.sent_external_id is null
                                  and not e.send_failed
                                  and e.id < o.id)
              order by o.id
              limit 1 for update skip locked)
update channels_gateway.outbox
set locked_until = now() + make_interval(secs => @lease_seconds::float8),
    locked_by    = @locked_by::uuid,
    attempts     = outbox.attempts + next.reclaimed::int
from next
where outbox.id = next.id
returning outbox.id, outbox.created, outbox.message_id, outbox.channel_id, outbox.external_chat_id,
    outbox.payload, outbox.sent_external_id, outbox.send_failed, outbox.attempts;

-- name: SetOutboxSentExternalID :execrows
update channels_gateway.outbox
set sent_external_id = @sent_external_id,
    attempts         = 0
where id = @id
  and locked_by = @locked_by::uuid;

-- name: SetOutboxSendFailed :execrows
update channels_gateway.outbox
set send_failed = true,
    attempts    = 0
where id = @id
  and locked_by = @locked_by::uuid;

-- name: ExtendOutbox :execrows
update channels_gateway.outbox
set locked_until = now() + make_interval(secs => @lease_seconds::float8)
where id = @id
  and locked_by = @locked_by::uuid;

-- name: CompleteOutbox :exec
update channels_gateway.outbox
set processed_at = now(),
    locked_by    = null,
    locked_until = null
where id = @id
  and locked_by = @locked_by::uuid;

-- name: RetryOutbox :exec
update channels_gateway.outbox
set attempts     = attempts + 1,
    next_try_at  = now() + make_interval(secs => @delay_seconds::float8),
    locked_by    = null,
    locked_until = null
where id = @id
  and locked_by = @locked_by::uuid;

-- name: FailOutbox :exec
update channels_gateway.outbox
set failed       = true,
    locked_by    = null,
    locked_until = null
where id = @id
  and locked_by = @locked_by::uuid;

-- name: ReleaseOutbox :exec
update channels_gateway.outbox
set next_try_at  = now(),
    locked_by    = null,
    locked_until = null
where id = @id
  and locked_by = @locked_by::uuid;

-- name: DeleteProcessedOutbox :execrows
delete
from channels_gateway.outbox
where processed_at < now() - make_interval(secs => @keep_seconds::float8);
