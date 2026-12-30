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
        with db.repository(write=True) as writer:
            assert writer.conn.execute("show transaction_read_only").fetchone() == (
                "off",
            )
            assert writer.conn.execute("show statement_timeout").fetchone() == ("1min",)
            writer.conn.execute("delete from metrics.daily where false")
    finally:
        db.close()


def test_metrics_foreign_keys_restrict_deletes(test_dsn):
    with psycopg.connect(test_dsn) as conn:
        keys = conn.execute(
            """select conname, confdeltype from pg_constraint
               where connamespace = 'metrics'::regnamespace and contype = 'f'"""
        ).fetchall()
        assert dict(keys) == {
            "fk_hourly_on_service_id": "r",
            "fk_daily_on_service_id": "r",
            "fk_hourly_on_client_id": "r",
        }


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


def test_provider_refund_without_local_refund(test_dsn, santa):
    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        start, end = bounds(stamp.date(), stamp.date() + timedelta(days=13))
        conn.execute(
            """update sales.payments set provider_refunded_amount=amount, run_id=null
               where service_id=%s and order_id='7-1'""",
            (service,),
        )
        repo.replace_hours(service, start, end)
        for snapshot in (False, True):
            row = repo.totals(service, start, end, None, snapshot)[0]
            assert row["gross"] == 60000
            assert row["refunds"] == 7 and row["returned"] == 3500


def test_snapshot_identity_and_audit_columns(test_dsn, santa):
    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        start, end = bounds(stamp.date(), stamp.date())
        repo.replace_hours(service, start, end)
        repo.save_day(service, start, end)
        hourly = conn.execute(
            "select id,created,updated from metrics.hourly where service_id=%s limit 1",
            (service,),
        ).fetchone()
        assert hourly[0] and hourly[1] and hourly[2] is None

        def daily():
            return conn.execute(
                "select id,created,updated from metrics.daily where service_id=%s and platform='all'",
                (service,),
            ).fetchall()

        (before,) = daily()
        assert before[0] and before[1] and before[2] is None
        repo.save_day(service, start, end)
        (after,) = daily()
        assert after[:2] == before[:2] and after[2] is not None


def test_payment_dates_and_order_cohort(test_dsn, santa):
    from metrics_service import calculate

    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        # One attempt before midnight, paid two weeks later. No other activity on these dates.
        start, end = bounds(
            stamp.date() + timedelta(days=14), stamp.date() + timedelta(days=14)
        )
        conn.execute(
            """update sales.payments set created=%s, captured_at=%s,
                     provider_refunded_amount=125 where service_id=%s and order_id='21-1'""",
            (start - timedelta(minutes=5), start + timedelta(minutes=5), service),
        )
        conn.execute(
            """insert into dialogs.messages(dialog_id,client_id,direction,text,processing_status,created)
                     select dialog,client,'inbound','demo','processed',%s from sample where i=22""",
            (start,),
        )
        conn.execute(
            """update sales.payments set status='pending', created=%s
                        where service_id=%s and order_id='150-1'""",
            (start - timedelta(minutes=4), service),
        )
        prior = calculate(
            repo.totals(service, start - timedelta(days=1), start, None, False)[0]
        )
        assert prior["attempts"] == 2 and prior["purchases"] == 0
        assert prior["paymentRate"] == 50 and prior["completedPaymentRate"] == 100
        assert prior["gross"] == 0
        cohort_start, cohort_end = bounds(stamp.date(), stamp.date())

        def paid_orders():
            return repo.totals(service, cohort_start, cohort_end, None, False)[0][
                "paidOrders"
            ]

        before = paid_orders()
        repo.replace_hours(service, start, end)
        for snapshot in (False, True):
            row = calculate(repo.totals(service, start, end, None, snapshot)[0])
            assert row["attempts"] == 0 and row["paymentRate"] is None
            assert row["purchases"] == 1 and row["gross"] == 500
            assert row["arpu"] == 0 and row["arppu"] == row["ticket"] == 500
            assert row["refunds"] == 0 and row["returned"] == 125 and row["net"] == 375
            if snapshot:
                assert (
                    row["median"]
                    == row["p95"]
                    == (
                        start + timedelta(minutes=4) - (stamp + timedelta(hours=17))
                    ).total_seconds()
                )
        conn.execute(
            """update workflow.runs set updated=%s where id=(select run from sample where i=21)""",
            (start,),
        )
        assert paid_orders() == before - 1


def test_skipped_and_removed_private_dialog(test_dsn, santa):
    with psycopg.connect(test_dsn) as conn, conn.transaction(force_rollback=True):
        _, service, stamp = santa(conn)
        repo = MetricsRepository(conn)
        start, end = bounds(stamp.date(), stamp.date() + timedelta(days=13))

        def telegram():
            return repo.totals(service, start, end, "telegram", False)[0]

        before = telegram()
        conn.execute("""update dialogs.messages set updated=null where direction='outbound'
                        and dialog_id=(select dialog from sample where i=1)""")
        conn.execute(
            "update dialogs.dialogs set removed=true where id=(select dialog from sample where i=1)"
        )
        conn.execute("""update channels_gateway.channel_bindings set dialog_id=null
                        where dialog_id=(select dialog from sample where i=1)""")
        after = telegram()
        assert after["failed"] == before["failed"] - 1 and after["skipped"] == 1
        assert (
            after["messages"] == before["messages"]
            and after["gross"] == before["gross"]
        )
