with bindings as (
    select b.dialog_id, b.client_id, c.platform
    from channels_gateway.channel_bindings b
    join channels_gateway.channels c on c.id = b.channel_id
    where c.service_id = %(service)s
), by_dialog as (
    select dialog_id, min(platform) as platform from bindings
    group by dialog_id having count(distinct platform) = 1
), by_client as (
    select client_id, min(platform) as platform from bindings
    group by client_id having count(distinct platform) = 1
), events as (
    select m.created, m.client_id, b.platform,
           case when m.direction = 'inbound' then 'incoming' else m.delivery_status end as kind,
           null::numeric as amount, false as refunded
    from dialogs.dialogs d
    join dialogs.messages m on m.dialog_id = d.id
    left join by_dialog b on b.dialog_id = d.id
    where (not %(audience_only)s or m.direction = 'inbound') and d.service_id = %(service)s and m.created >= %(start)s and m.created < %(end)s
    union all
    select s.created, s.client_id, b.platform, 'join', null, false
    from dialogs.service_clients s
    left join by_client b on b.client_id = s.client_id
    where s.service_id = %(service)s and s.created >= %(start)s and s.created < %(end)s
    union all
    select p.created, p.client_id, b.platform, 'attempt',
           case when p.status = 'succeeded' then (p.request #>> '{amount,value}')::numeric end,
           r.status = 'succeeded'
    from sales.payments p
    join sales.connections c on c.id = p.connection_id and c.service_id = p.service_id
    left join workflow.runs w on w.id = p.run_id and w.service_id = p.service_id
    left join by_dialog b on b.dialog_id = w.dialog_id
    left join sales.refunds r on r.payment_id = p.id
    where not %(audience_only)s and p.service_id = %(service)s and not c.test and p.request #>> '{amount,currency}' = 'RUB'
      and p.created >= %(start)s and p.created < %(end)s
)
