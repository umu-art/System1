"""Run only against a disposable migrated database. All fixture writes roll back."""

from datetime import timedelta
from uuid import uuid4

import psycopg
import pytest

from hourly import refresh, report

pytestmark = pytest.mark.integration


def test_dashboard(test_dsn, santa):
    with psycopg.connect(test_dsn) as db, db.transaction(force_rollback=True):
        owner, service, start = santa(db)
        end = start + timedelta(days=14)
        args = db, owner, service, start, end
        count = refresh(*args)
        assert count == refresh(*args) == 1284
        totals, *days = report(*args)
        assert totals == {
            "day": None,
            "active": 1000,
            "converted": 100,
            "payers": 100,
            "messages": 8200,
            "added": 1000,
            "sent": 985,
            "failed": 10,
            "pending": 5,
            "attempts": 170,
            "purchases": 120,
            "refunds": 6,
            "gross": 60000,
            "returned": 3000,
            "net": 57000,
            "ticket": 500,
            "arppu": 600,
            "conversion": 10,
        }
        assert sum(d["active"] for d in days) == 1200
        assert report(*args, platform="max")[0]["active"] == 333
        assert report(*args, platform="telegram")[0]["active"] == 667
        assert not report(db, owner, service, end, end + timedelta(hours=1))
        with pytest.raises(PermissionError):
            report(db, uuid4(), service, start, end)
        with pytest.raises(ValueError):
            refresh(db, owner, service, start + timedelta(minutes=1), end)
        db.execute(
            """update sales.refunds r set status='canceled' from sales.payments p
                      where p.id=r.payment_id and p.service_id=%s and p.order_id='1-1'""",
            (service,),
        )
        refresh(*args)
        assert report(*args)[0]["net"] == 57500
        db.execute(
            "update sales.connections set test=true where service_id=%s", (service,)
        )
        refresh(*args)
        row = report(*args)[0]
        assert row["gross"] == row["attempts"] == 0
        assert row["ticket"] is None and row["arppu"] is None
