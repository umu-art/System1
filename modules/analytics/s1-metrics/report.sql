, people as (
    select date_trunc(%(interval)s, bucket, %(zone)s) as period, client_id,
           sum(incoming) as messages, sum(joins) as added,
           sum(skipped) as skipped, sum(successful_attempts) as successful_attempts,
           sum(completed_attempts) as completed_attempts, sum(orders) as orders, sum(paid_orders) as paid_orders,
           sum(sent) as sent, sum(failed) as failed, sum(pending) as pending,
           sum(attempts) as attempts, sum(purchases) as purchases,
           sum(refunds) as refunds, sum(gross) as gross, sum(returned) as returned
    from source
    where (%(platform)s::text is null or platform = %(platform)s)
    group by grouping sets ((period, client_id), (client_id))
), delays as (
    select date_trunc(%(interval)s, bucket, %(zone)s) as period, seconds
    from source cross join lateral unnest(payment_seconds) as t(seconds)
    where %(snapshot)s and (%(platform)s::text is null or platform = %(platform)s)
), timing as (
    select period, percentile_cont(0.5) within group (order by seconds) as median,
           percentile_cont(0.95) within group (order by seconds) as p95
    from delays group by grouping sets ((period), ())
), totals as (
    select period, count(client_id) filter (where messages > 0) as active,
           count(client_id) filter (where messages > 0 and purchases > 0) as converted,
           count(client_id) filter (where purchases > 0) as payers,
           sum(skipped) as skipped, sum(successful_attempts) as "successfulAttempts",
           sum(completed_attempts) as "completedAttempts", sum(orders) as orders, sum(paid_orders) as "paidOrders",
           sum(gross) filter (where client_id is not null and messages > 0) as active_gross,
           sum(messages) as messages, sum(added) as added, sum(sent) as sent,
           sum(failed) as failed, sum(pending) as pending, sum(attempts) as attempts,
           sum(purchases) as purchases, sum(refunds) as refunds, sum(gross) as gross,
           sum(returned) as returned,
           sum(gross) filter (where client_id is not null) as identified,
           sum(greatest(purchases - 1, 0)) filter (where client_id is not null) as repeats
    from people group by period
)
select t.*, d.median, d.p95 from totals t left join timing d
on t.period is not distinct from d.period order by t.period nulls first
