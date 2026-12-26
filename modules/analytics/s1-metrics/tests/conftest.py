import base64
import os
from datetime import UTC, datetime
from pathlib import Path
from time import time
from uuid import uuid4

import jwt
import psycopg
import pytest
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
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


@pytest.fixture
def issuer(monkeypatch):
    private = Ed25519PrivateKey.generate()
    monkeypatch.setenv(
        "JWT_PUBLIC_KEY",
        base64.b64encode(private.public_key().public_bytes_raw()).decode(),
    )

    def issue(user_id, ttl=600, role="classic"):
        now = int(time())
        return jwt.encode(
            {"sub": str(user_id), "iat": now, "exp": now + ttl, "role": role},
            private,
            algorithm="EdDSA",
        )

    return issue


@pytest.fixture(autouse=True)
def isolated_settings(monkeypatch):
    for key in ("DATABASE_URL", "METRICS_WRITER_URL"):
        monkeypatch.setenv(key, "host=127.0.0.1 port=1 dbname=unconfigured")
    monkeypatch.setenv("METRICS_JOB_KEY", "test-job")
    monkeypatch.delenv("METRICS_REQUESTS_PER_MINUTE", raising=False)
