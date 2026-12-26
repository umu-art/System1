"""Manual backfill for the same daily transactions as the scheduled API."""

import argparse
import os
from datetime import UTC, datetime
from uuid import UUID
from zoneinfo import ZoneInfo

import psycopg
from metrics_service import DAY, MOSCOW, calculate
from repository import MetricsRepository


def scope(repo, owner, service, start, end):
    if (
        any(
            t.utcoffset() is None
            or t.astimezone(UTC).minute
            or t.second
            or t.microsecond
            for t in (start, end)
        )
        or start >= end
    ):
        raise ValueError("Expected increasing UTC hour boundaries")
    if repo.owner(service) != owner:
        raise PermissionError("Service unavailable")


def refresh(conn, owner, service, start, end):
    repo = MetricsRepository(conn)
    with conn.transaction():
        scope(repo, owner, service, start, end)
        count = repo.replace_hours(service, start, end)
        return count


def report(conn, owner, service, start, end, platform=None, zone="Europe/Moscow"):
    repo = MetricsRepository(conn)
    scope(repo, owner, service, start, end)
    result = []
    for raw in repo.totals(service, start, end, platform, True, zone=zone):
        row = calculate(raw)
        result.append(
            dict(
                day=row["period"].astimezone(ZoneInfo(zone)).date()
                if row["period"]
                else None,
                **{
                    k: row[k]
                    for k in [
                        "active",
                        "converted",
                        "payers",
                        "messages",
                        "added",
                        "sent",
                        "failed",
                        "pending",
                        "attempts",
                        "purchases",
                        "refunds",
                        "gross",
                        "returned",
                        "net",
                        "ticket",
                        "arppu",
                        "conversion",
                    ]
                },
            )
        )
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("owner", type=UUID)
    parser.add_argument("service", type=UUID)
    parser.add_argument("start", type=datetime.fromisoformat)
    parser.add_argument("end", type=datetime.fromisoformat)
    args = parser.parse_args()
    with psycopg.connect(os.environ["METRICS_WRITER_URL"], autocommit=True) as conn:
        repo = MetricsRepository(conn)
        scope(repo, args.owner, args.service, args.start, args.end)
        start, end = args.start.astimezone(MOSCOW), args.end.astimezone(MOSCOW)
        if start.hour or end.hour or end > datetime.now(MOSCOW):
            parser.error("Use complete Moscow days")
        while start < end:
            with conn.transaction():
                count = refresh(conn, args.owner, args.service, start, start + DAY)
                repo.save_day(args.service, start, start + DAY)
            print(start.date(), count)
            start += DAY
