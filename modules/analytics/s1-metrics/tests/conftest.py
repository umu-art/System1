import os
from datetime import UTC, datetime
from pathlib import Path
from uuid import uuid4

import psycopg
import pytest
from psycopg import sql
from psycopg.conninfo import make_conninfo

HERE = Path(__file__).resolve().parent
MIGRATIONS = HERE.parents[3] / "db/postgres/migrations"


@pytest.fixture(scope="session")
def temporary_dsn():
    admin = os.getenv("METRICS_TEST_ADMIN_DSN")
    if not admin:
        pytest.skip(
            "Set METRICS_TEST_ADMIN_DSN on a disposable PostgreSQL instance with CREATEDB"
        )
    name = "test_metrics_" + uuid4().hex
    dsn = make_conninfo(admin, dbname=name)
    with psycopg.connect(admin, autocommit=True) as db:
        db.execute(
            sql.SQL("CREATE DATABASE {} TEMPLATE template0").format(
                sql.Identifier(name)
            )
        )
        try:
            scripts = sorted(
                MIGRATIONS.glob("V*__*.sql"),
                key=lambda p: tuple(map(int, p.name[1:].split("__")[0].split("_"))),
            )
            assert scripts, MIGRATIONS
            with psycopg.connect(dsn, autocommit=True) as target:
                for script in scripts:
                    target.execute(script.read_text(encoding="utf-8-sig"))
            yield dsn
        finally:
            db.execute(sql.SQL("DROP DATABASE {}").format(sql.Identifier(name)))


@pytest.fixture(scope="session")
def test_dsn(request):
    if os.getenv("METRICS_TEST_ADMIN_DSN"):
        return request.getfixturevalue("temporary_dsn")
    dsn = os.getenv("TEST_DATABASE_URL") or os.getenv("METRICS_TEST_DSN")
    if not dsn:
        pytest.skip("Set TEST_DATABASE_URL to an isolated migrated test database")
    return dsn


@pytest.fixture
def santa():
    def seed(db):
        owner, service = uuid4(), uuid4()
        start = datetime(2024, 12, 1, tzinfo=UTC)
        psycopg.ClientCursor(db).execute(
            (HERE / "santa.sql").read_text(encoding="utf-8-sig"),
            {"owner": owner, "service": service, "start": start},
        )
        return owner, service, start

    return seed
