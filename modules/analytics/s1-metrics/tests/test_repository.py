from datetime import timedelta

import psycopg
import pytest

from metrics_service import bounds
from repository import Database, MetricsRepository

pytestmark = pytest.mark.integration


def test_reader_cannot_mutate_data(test_dsn):
    db = Database(test_dsn)
    try:
        with (
            pytest.raises(psycopg.errors.ReadOnlySqlTransaction),
            db.repository() as repo,
        ):
            repo.conn.execute("delete from metrics.daily where false")
        with db.repository() as repo:
            assert repo.conn.execute("show statement_timeout").fetchone() == ("3s",)
            assert repo.conn.execute(
                "show max_parallel_workers_per_gather"
            ).fetchone() == ("0",)
    finally:
        db.close()


def test_snapshot_rollback_preserves_previous_day(test_dsn, santa):
    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        day = stamp.date()
        start, end = bounds(day, day)
        repo.replace_hours(service, start, end)
        repo.save_day(service, start, end)

        def stored():
            return repo.totals(service, start, end, None, True), repo.daily(
                service, day, day, None
            )

        before = stored()
        assert before[0][0]["active"] == before[1][0]["wau"] == 116
        with pytest.raises(psycopg.errors.DivisionByZero), conn.transaction():
            conn.execute(
                "update sales.connections set test=true where service_id=%s", (service,)
            )
            repo.replace_hours(service, start, end)
            assert stored()[0][0]["gross"] == 0
            conn.execute("select 1/0")
        assert stored() == before


def test_refunds_and_test_shops(test_dsn, santa):
    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        start, end = bounds(stamp.date(), stamp.date() + timedelta(days=13))

        def live():
            return repo.totals(service, start, end, None, False)[0]

        assert live()["returned"] == 3000
        conn.execute(
            "update sales.connections set test=true where service_id=%s", (service,)
        )
        row = live()
        assert row["gross"] == row["returned"] == row["attempts"] == 0
        assert row["active"] == 1000
