select %(service)s::uuid as service_id, date_trunc('hour', created, 'UTC') as bucket,
       coalesce(platform, 'unknown') as platform, client_id,
       count(*) filter (where kind = 'join') as joins,
       count(*) filter (where kind = 'incoming') as incoming,
       count(*) filter (where kind = 'sent') as sent,
       count(*) filter (where kind = 'failed') as failed,
       count(*) filter (where kind = 'pending') as pending,
       count(*) filter (where kind = 'attempt') as attempts,
       count(amount) as purchases, count(amount) filter (where refunded) as refunds,
       coalesce(sum(amount), 0) as gross, coalesce(sum(amount) filter (where refunded), 0) as returned,
       min(created) filter (where kind = 'incoming') as first_message,
       min(created) filter (where kind = 'attempt') as first_attempt
from events group by 2, 3, 4
