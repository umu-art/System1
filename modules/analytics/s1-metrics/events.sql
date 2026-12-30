with bindings as (
    select b.dialog_id, b.client_id, c.platform
    from channels_gateway.channel_bindings b
    join channels_gateway.channels c on c.id = b.channel_id
    where c.service_id = %(service)s
), by_client as (
    select client_id, min(platform) as platform from bindings
    group by client_id having count(distinct platform) = 1
), by_dialog as (
    select dialog_id, min(platform) as platform from bindings
    group by dialog_id having count(distinct platform) = 1
    union all
    select d.id, min(b.platform)
    from dialogs.dialogs d
    join dialogs.dialog_clients dc on dc.dialog_id = d.id
    join by_client b on b.client_id = dc.client_id
    where d.service_id = %(service)s and d.removed and d.type = 'private'
      and not exists (select 1 from bindings x where x.dialog_id = d.id)
    group by d.id having count(*) = 1
), payments as (
    select p.created, p.run_id, client.id as client_id, b.platform, p.status,
           p.amount, p.refunded_amount, p.captured_at,
           coalesce(p.captured_at, p.created) as paid_at
    from sales.payment_analytics p
    left join dialogs.clients client on client.id = p.client_id
    left join workflow.runs w on w.id = p.run_id and w.service_id = p.service_id
    left join by_dialog b on b.dialog_id = w.dialog_id
    where not %(audience_only)s and p.service_id = %(service)s and not p.test
      and p.currency = 'RUB' and p.amount > 0
      and (p.created >= %(start)s and p.created < %(end)s
        or p.captured_at >= %(start)s and p.captured_at < %(end)s)
), runs as (
    select w.id, w.created, c.id as client_id, b.platform, msg.started,
           case when w.status in ('completed','failed') then w.updated end as finished
    from workflow.runs w
    join dialogs.clients c on c.id = w.client_id
    left join by_dialog b on b.dialog_id = w.dialog_id
    cross join lateral (
        select min(m.created) as started
        from workflow.inbound_messages i
        join dialogs.messages m on m.id = i.id
        where i.run_id = w.id and m.dialog_id = w.dialog_id
          and m.client_id = w.client_id and m.direction = 'inbound'
    ) msg
    where not %(audience_only)s and w.service_id = %(service)s and msg.started is not null
      and (w.created >= %(start)s and w.created < %(end)s
        or w.id in (select run_id from payments where status = 'succeeded' and captured_at is not null))
), first_paid as (
    -- A payment outside the report can still convert an order started inside it.
    select r.id, case when bool_and(p.captured_at is not null)
                      then min(p.captured_at) end as captured_at
    from runs r join sales.payment_analytics p on p.run_id = r.id and p.service_id = %(service)s
    where p.status = 'succeeded' and not p.test and p.currency = 'RUB' and p.amount > 0
      and coalesce(p.captured_at, p.created) >= r.started
      and (r.finished is null or coalesce(p.captured_at, p.created) <= r.finished)
    group by r.id
), events as (
    select m.created, m.client_id, b.platform,
           case when m.direction = 'inbound' then 'incoming'
                when m.delivery_status = 'failed' and m.updated is null then 'skipped'
                else m.delivery_status end as kind,
           null::numeric as amount, null::numeric as returned, null::text as status,
           null::double precision as seconds
    from dialogs.dialogs d
    join dialogs.messages m on m.dialog_id = d.id
    left join by_dialog b on b.dialog_id = d.id
    where (not %(audience_only)s or m.direction = 'inbound') and d.service_id = %(service)s
      and m.created >= %(start)s and m.created < %(end)s
    union all
    select s.created, s.client_id, b.platform, 'join', null, null, null, null
    from dialogs.service_clients s
    left join by_client b on b.client_id = s.client_id
    where s.service_id = %(service)s and s.created >= %(start)s and s.created < %(end)s
    union all
    select created, client_id, platform, 'attempt', null, null, status, null
    from payments where created >= %(start)s and created < %(end)s
    union all
    select paid_at, client_id, platform, 'purchase', amount, refunded_amount, null, null
    from payments where status = 'succeeded' and paid_at >= %(start)s and paid_at < %(end)s
    union all
    select r.created, r.client_id, r.platform, 'order', null, null,
           case when f.id is not null then 'succeeded' end, null
    from runs r left join first_paid f on f.id = r.id
    where r.created >= %(start)s and r.created < %(end)s
    union all
    select f.captured_at, r.client_id, r.platform, 'timing', null, null, null,
           extract(epoch from f.captured_at - r.started)
    from first_paid f join runs r on r.id = f.id
    where f.captured_at >= %(start)s and f.captured_at < %(end)s
)
