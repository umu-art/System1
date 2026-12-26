from contextlib import contextmanager
from datetime import timedelta
from pathlib import Path

from psycopg.rows import dict_row
from psycopg_pool import ConnectionPool


def _sql(name):
    return Path(__file__).with_name(name + ".sql").read_text(encoding="utf-8-sig")


EVENTS = _sql("events")
HOURS = _sql("refresh")
DAILY = EVENTS + "\n" + _sql("daily")
INSERT = (
    EVENTS
    + """
insert into metrics.hourly (service_id, bucket, platform, client_id, joins, incoming,
    sent, failed, pending, attempts, purchases, refunds, gross, returned, first_message, first_attempt,
    skipped, successful_attempts, completed_attempts, orders, paid_orders, payment_seconds)
"""
    + HOURS
)
LIVE = EVENTS + ", source as (" + HOURS + ")"
STORED = """with source as (
    select bucket, platform, client_id, joins, incoming, sent, failed, pending,
           attempts, purchases, refunds, gross, returned, first_message, first_attempt,
           skipped, successful_attempts, completed_attempts, orders, paid_orders, payment_seconds
    from metrics.hourly where service_id = %(service)s
      and bucket >= %(start)s and bucket < %(end)s
)"""
REPORT = _sql("report")


class MetricsRepository:
    def __init__(self, conn):
        self.conn = conn

    def user_role(self, user_id):
        row = self.conn.execute(
            "select role from owners.owners where id = %s and not removed", (user_id,)
        ).fetchone()
        return row[0] if row else None

    def can_see_service(self, service_id, user_id, can_see_all):
        return self.conn.execute(
            """
            select exists (
                select 1 from owners.services
                where id = %s and not removed and (%s::boolean or owner_id = %s)
            )
            """,
            (service_id, can_see_all, user_id),
        ).fetchone()[0]

    def owner(self, service):
        row = self.conn.execute(
            """
            select o.id from owners.services s join owners.owners o on o.id=s.owner_id
            where s.id=%s and not s.removed and not o.removed
        """,
            (service,),
        ).fetchone()
        return row[0] if row else None

    def replace_hours(self, service, start, end):
        args = {"service": service, "start": start, "end": end, "audience_only": False}
        self.conn.execute(
            "select pg_advisory_xact_lock(hashtextextended(%s::uuid::text,0))",
            (service,),
        )
        self.conn.execute(
            """
            delete from metrics.hourly where service_id=%(service)s
            and bucket >= %(start)s and bucket < %(end)s
        """,
            args,
        )
        return self.conn.execute(INSERT, args).rowcount

    def save_day(self, service, start, end):
        self.conn.execute(
            DAILY,
            {
                "service": service,
                "date": start.date(),
                "start": start - timedelta(days=29),
                "week": start - timedelta(days=6),
                "yesterday": start - timedelta(days=1),
                "today": start,
                "end": end,
                "audience_only": True,
            },
        )

    def daily(self, service, first, last, platform):
        with self.conn.cursor(row_factory=dict_row) as cur:
            return cur.execute(
                """
                select day, coalesce(updated, created) as refreshed, wau, mau,
                       returning_count as returning_clients, retention
                from metrics.daily where service_id=%s and day between %s and %s and platform=%s and calculation_version=2
                order by day
            """,
                (service, first, last, platform or "all"),
            ).fetchall()

    def totals(
        self,
        service,
        start,
        end,
        platform,
        snapshot,
        interval="day",
        zone="Europe/Moscow",
    ):
        with self.conn.cursor(row_factory=dict_row) as cur:
            return cur.execute(
                (STORED if snapshot else LIVE) + "\n" + REPORT,
                {
                    "service": service,
                    "start": start,
                    "end": end,
                    "zone": zone,
                    "platform": platform,
                    "snapshot": snapshot,
                    "interval": interval,
                    "audience_only": False,
                },
            ).fetchall()


class Database:
    def __init__(self, read_url, write_url=None):
        self.read = self._pool(read_url, 2, 0.5)
        self.write = self._pool(write_url, 1, 5)

    @staticmethod
    def _pool(url, size, timeout):
        if not url:
            return None
        return ConnectionPool(
            url,
            min_size=0,
            max_size=size,
            timeout=timeout,
            max_waiting=10,
            open=True,
            kwargs={"connect_timeout": 3, "autocommit": True},
        )

    @contextmanager
    def repository(self, write=False):
        pool = self.write if write else self.read
        if not pool:
            raise ConnectionError("Database not configured")
        with pool.connection() as conn, conn.transaction():
            if write:
                conn.execute("set transaction isolation level repeatable read")
                conn.execute("set local statement_timeout = '60s'")
                conn.execute("set local lock_timeout = '2s'")
                conn.execute("select pg_advisory_xact_lock(742009921)")
            else:
                conn.execute(
                    "set transaction isolation level repeatable read, read only"
                )
                conn.execute("set local statement_timeout = '3s'")
                conn.execute("set local lock_timeout = '300ms'")
                conn.execute("set local max_parallel_workers_per_gather = 0")
            yield MetricsRepository(conn)

    def check_ready(self):
        if self.read is None:
            raise ConnectionError("Read pool not configured")
        with self.read.connection(timeout=0.5) as conn:
            ConnectionPool.check_connection(conn)

    def close(self):
        for pool in (self.read, self.write):
            if pool:
                pool.close()
