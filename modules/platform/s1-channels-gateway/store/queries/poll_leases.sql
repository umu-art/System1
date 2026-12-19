-- name: ClaimPollLease :one
with next as (select c.id
              from channels_gateway.channels c
                       join owners.services s on s.id = c.service_id
                       left join channels_gateway.channel_poll_leases l on l.channel_id = c.id
              where c.platform = any (@platforms::varchar[])
                and c.status = 'active'
                and not c.removed
                and not s.removed
                and (l.lease_until is null or l.lease_until <= now())
              order by l.lease_until nulls first, c.id
              limit 1 for no key update of c skip locked)
insert
into channels_gateway.channel_poll_leases (channel_id, owner, lease_until)
select next.id, @owner::uuid, now() + make_interval(secs => @lease_seconds::float8)
from next
on conflict (channel_id) do update
    set owner       = excluded.owner,
        lease_until = excluded.lease_until
where channel_poll_leases.lease_until is null
   or channel_poll_leases.lease_until <= now()
returning channel_id, cursor;

-- name: ExtendPollLease :execrows
update channels_gateway.channel_poll_leases
set lease_until = now() + make_interval(secs => @lease_seconds::float8)
where channel_id = @channel_id
  and owner = @owner::uuid;

-- name: SavePollCursor :execrows
update channels_gateway.channel_poll_leases
set cursor = @cursor
where channel_id = @channel_id
  and owner = @owner::uuid;

-- name: ReleasePollLease :exec
update channels_gateway.channel_poll_leases
set owner       = null,
    lease_until = null
where channel_id = @channel_id
  and owner = @owner::uuid;
