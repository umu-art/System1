from collections import OrderedDict
from datetime import UTC, datetime, time, timedelta
from decimal import ROUND_HALF_UP, Decimal
from threading import Lock
from time import monotonic
from zoneinfo import ZoneInfo

from access import InactiveUser, User
from catalog import CATALOG

MOSCOW = ZoneInfo("Europe/Moscow")
DAY = timedelta(days=1)


class InvalidRequest(ValueError):
    pass


def ratio(a, b, scale=1):
    if b:
        return Decimal((a or 0) * scale / Decimal(b)).quantize(
            Decimal("0.01"), rounding=ROUND_HALF_UP
        )


def calculate(row):
    return dict(
        row,
        net=row["gross"] - row["returned"],
        conversion=ratio(row["converted"], row["active"], 100),
        ticket=ratio(row["gross"], row["purchases"]),
        paymentRate=ratio(row["successfulAttempts"], row["attempts"], 100),
        completedPaymentRate=ratio(
            row["successfulAttempts"], row["completedAttempts"], 100
        ),
        orderConversion=ratio(row["paidOrders"], row["orders"], 100),
        successRate=ratio(row["sent"], row["sent"] + row["failed"], 100),
        arpu=ratio(row["active_gross"], row["active"]),
        arppu=ratio(row["identified"], row["payers"]),
    )


def bounds(first, last):
    if not 0 <= (last - first).days < 31 or first.year < 1971 or last.year > 9998:
        raise InvalidRequest("Ожидается период от 1 до 31 дня")
    return datetime.combine(first, time.min, MOSCOW), datetime.combine(
        last + DAY, time.min, MOSCOW
    )


def coverage(first, last, mode, stamp, series):
    requested = [first + DAY * n for n in range((last - first).days + 1)]
    if mode == "snapshot":
        ready = {row["period"].astimezone(MOSCOW).date() for row in series}
        return [day for day in requested if day not in ready], []
    today = stamp.astimezone(MOSCOW).date()
    return [day for day in requested if day > today], [
        today
    ] if today in requested else []


def fields(section, mode, metric):
    ids = [
        k
        for k, d in CATALOG.items()
        if d.available
        and d.mode == mode
        and (section == "overview" or d.section == section)
    ]
    if section == "funnel":
        ids += [
            "attempts",
            "successfulAttempts",
            "completedAttempts",
            "paymentRate",
            "completedPaymentRate",
            "purchases",
        ]
    if metric is not None:
        if metric not in ids:
            raise InvalidRequest("Показатель недоступен для этого источника")
        return [metric]
    return ids


def snapshot_rows(rows, days):
    points = {r["period"].astimezone(MOSCOW).date(): calculate(r) for r in rows[1:]}
    series = []
    for d in days:
        p = points.get(
            d["day"],
            {"period": datetime.combine(d["day"], time.min, MOSCOW), "repeats": 0},
        )
        p.update(
            wau=d["wau"],
            mau=d["mau"],
            returning=d["returning_clients"],
            retention=d["retention"],
        )
        series.append(p)
    total = calculate(rows[0]) if rows else {"repeats": 0}
    for k in ("wau", "mau", "returning", "retention"):
        total[k] = series[-1][k]
    return total, series


class MetricsService:
    def __init__(self, db):
        self.db = db
        self.cache = OrderedDict()
        self.lock = Lock()

    def active_user(self, identity):
        with self.db.repository() as repo:
            role = repo.user_role(identity)
        if role is None:
            raise InactiveUser
        return User(identity, role)

    def refresh(self, service, day):
        start, end = bounds(day, day)
        if day >= datetime.now(MOSCOW).date():
            raise InvalidRequest("Нужен завершённый день")
        with self.db.repository(write=True) as repo:
            if not repo.owner(service):
                raise PermissionError
            # Revisit only existing snapshots, leaving gaps visible to the dashboard.
            for previous in repo.daily(service, day - 6 * DAY, day - DAY, None):
                prior = datetime.combine(previous["day"], time.min, MOSCOW)
                repo.replace_hours(service, prior, prior + DAY)
                repo.save_day(service, prior, prior + DAY)
            count = repo.replace_hours(service, start, end)
            repo.save_day(service, start, end)
        return count

    def read(
        self, user: User, service, first, last, channel, mode, interval, section, metric
    ):
        start, end = bounds(first, last)
        snapshot = mode == "snapshot"
        if interval == "hour" and (snapshot or (last - first).days >= 7):
            raise InvalidRequest("Почасовой ряд доступен в realtime до семи дней")
        ids = fields(section, mode, metric)
        platform = None if channel == "all" else channel
        with self.db.repository() as repo:
            user.check_service(repo, service)
            if snapshot:
                days = repo.daily(service, first, last, platform)
                if not days:
                    return ids, None, {}, []
                stamp = min(d["refreshed"] for d in days)
                version = tuple((d["day"], d["refreshed"]) for d in days)
            else:
                stamp = datetime.now(UTC)
                version = None
            key = (user.id, service, first, last, platform, mode, interval, version)
            with self.lock:
                hit = self.cache.get(key)
            if hit and hit[0] > monotonic():
                return ids, *hit[1:]
            rows = repo.totals(service, start, end, platform, snapshot, interval)
        if snapshot:
            total, series = snapshot_rows(rows, days)
            if len(days) != (last - first).days + 1:
                total = {}
        else:
            total = calculate(rows[0]) if rows else {}
            series = list(map(calculate, rows[1:]))
        with self.lock:
            self.cache[key] = (
                monotonic() + (600 if snapshot else 30),
                stamp,
                total,
                series,
            )
            if len(self.cache) > 128:
                self.cache.popitem(last=False)
        return ids, stamp, total, series
