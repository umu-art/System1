, channels(platform) as (
    values ('all'), ('telegram'), ('max'), ('unknown')
), people as (
    select c.platform, e.client_id,
           bool_or(kind = 'incoming' and created >= %(today)s) as active,
           bool_or(kind = 'incoming' and created < %(today)s) as prior,
           bool_or(kind = 'incoming' and created >= %(week)s) as weekly,
           bool_or(kind = 'incoming') as monthly,
           bool_or(kind = 'join' and created >= %(yesterday)s and created < %(today)s) as cohort
    from events e join channels c on c.platform = 'all' or c.platform = coalesce(e.platform, 'unknown')
    where e.client_id is not null and e.kind in ('incoming', 'join')
    group by c.platform, e.client_id
)
insert into metrics.daily (service_id, day, platform, wau, mau, returning_count, retention, calculation_version)
select %(service)s, %(date)s, c.platform,
       count(*) filter (where weekly), count(*) filter (where monthly),
       count(*) filter (where active and prior),
       round(100.0 * count(*) filter (where cohort and active)
             / nullif(count(*) filter (where cohort), 0), 2), 2
from channels c left join people p using (platform)
group by c.platform
on conflict (service_id, day, platform) do update
set wau = excluded.wau, mau = excluded.mau, returning_count = excluded.returning_count,
    retention = excluded.retention, calculation_version = excluded.calculation_version, updated = statement_timestamp()
