from datetime import UTC, date, datetime, timedelta
from decimal import Decimal
from unittest.mock import MagicMock

import metrics_service
import pytest
from access import User
from metrics_service import (
    MetricsService,
    bounds,
    calculate,
    fields,
    ratio,
    snapshot_rows,
)

pytestmark = pytest.mark.unit
DAY = date(2024, 12, 1)


@pytest.mark.parametrize(
    "a,b,expected", [(1, 8, "0.13"), (2, 3, "0.67"), (0, 4, "0.00")]
)
def test_rounding(a, b, expected):
    assert ratio(a, b) == Decimal(expected)


def test_financial_denominators():
    row = {
        "gross": 1000,
        "returned": 250,
        "converted": 2,
        "active": 8,
        "purchases": 4,
        "attempts": 5,
        "successfulAttempts": 3,
        "completedAttempts": 4,
        "paidOrders": 1,
        "orders": 2,
        "active_gross": 800,
        "sent": 2,
        "failed": 1,
        "identified": 900,
        "payers": 3,
    }
    result = calculate(row)
    assert result["net"] == 750
    assert result["ticket"] == 250
    assert result["arpu"] == 100
    assert result["arppu"] == 300
    assert result["conversion"] == 25
    assert result["paymentRate"] == 60
    assert result["completedPaymentRate"] == 75
    assert result["orderConversion"] == 50
    assert result["successRate"] == Decimal("66.67")
    empty = calculate(dict.fromkeys(row, 0))
    for key in ("ticket", "arpu", "arppu", "conversion", "paymentRate", "successRate"):
        assert empty[key] is None


def test_inclusive_moscow_month():
    start, end = bounds(DAY, date(2024, 12, 31))
    assert start == datetime(2024, 11, 30, 21, tzinfo=UTC)
    assert end == datetime(2024, 12, 31, 21, tzinfo=UTC)


@pytest.mark.parametrize("offset", [-1, 31])
def test_invalid_dates(offset):
    with pytest.raises(ValueError):
        bounds(DAY, DAY + timedelta(days=offset))


def test_sources_are_disjoint():
    live = set(fields("overview", "realtime", None))
    stored = set(fields("overview", "snapshot", None))
    assert live.isdisjoint(stored)
    assert "gross" in live and "arppu" in stored
    for metric in ("arppu", "apiCost", "missing"):
        with pytest.raises(ValueError):
            fields("overview", "realtime", metric)


def test_rolling_metrics_use_last_day_even_without_events():
    days = [
        {
            "day": DAY + timedelta(days=i),
            "wau": 7 - i,
            "mau": 14,
            "returning_clients": i,
            "retention": None,
        }
        for i in range(2)
    ]
    total, series = snapshot_rows([], days)
    assert [p["wau"] for p in series] == [7, 6]
    assert total == {
        "wau": 6,
        "mau": 14,
        "returning": 1,
        "retention": None,
        "repeats": 0,
    }


def test_cache_respects_channel_expiration_and_revoked_access(monkeypatch):
    db = MagicMock()
    repo = db.repository.return_value.__enter__.return_value
    repo.can_see_service.return_value = True
    repo.totals.return_value = []
    service = MetricsService(db)
    now = 100
    monkeypatch.setattr(metrics_service, "monotonic", lambda: now)

    def read(channel):
        return service.read(
            User("owner", "classic"),
            "app",
            DAY,
            DAY,
            channel,
            "realtime",
            "day",
            "overview",
            None,
        )

    read("all")
    now += 29
    read("all")
    assert repo.totals.call_count == 1
    read("max")
    assert repo.totals.call_count == 2
    now += 1
    read("all")
    assert repo.totals.call_count == 3
    repo.can_see_service.return_value = False
    with pytest.raises(PermissionError):
        read("all")
    assert repo.totals.call_count == 3


def test_coverage_uses_moscow_day_at_read_time():
    stamp = datetime(2024, 12, 1, 21, 0, tzinfo=UTC)
    missing, partial = metrics_service.coverage(
        DAY, DAY + 2 * timedelta(days=1), "realtime", stamp, []
    )
    assert partial == [date(2024, 12, 2)]
    assert missing == [date(2024, 12, 3)]
    assert metrics_service.coverage(DAY, DAY, "realtime", stamp, []) == ([], [])
