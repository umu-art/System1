import secrets
from contextlib import contextmanager
from time import time
from uuid import uuid4

import jwt
import psycopg
import pytest
from access import User
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from fastapi.testclient import TestClient
from main import app
from repository import MetricsRepository

ROOT = "/api/metrics"


pytestmark = pytest.mark.integration


def test_public(issuer):
    with TestClient(app) as client:
        assert client.get(ROOT + "/info").json()["service"] == "s1-metrics"
        assert client.get(ROOT + "/catalog").status_code == 401
        client.cookies.set("s1_token", "broken")
        assert client.get(ROOT + "/catalog").status_code == 401


def test_routes(monkeypatch, test_dsn, santa, issuer):
    key = secrets.token_hex(32)
    monkeypatch.setenv("METRICS_JOB_KEY", key)
    day = "2024-12-01"
    with (
        psycopg.connect(test_dsn) as db,
        db.transaction(force_rollback=True),
        TestClient(app) as client,
    ):
        owner, service, _ = santa(db)
        args = {"serviceId": str(service), "first": day, "last": day}

        @contextmanager
        def repository(write=False):
            with db.transaction():
                yield MetricsRepository(db)

        monkeypatch.setattr(app.state.metrics.db, "repository", repository)

        def login(who, ttl=600):
            client.cookies.set("s1_token", issuer(who, ttl))

        def get(path, **params):
            return client.get(ROOT + "/" + path, params={**args, **params})

        def refresh(secret):
            return client.post(
                "/internal/metrics/snapshot",
                params={"serviceId": service, "day": day},
                headers={"X-Metrics-Key": secret},
            )

        login(owner, -1)
        assert get("dashboard/overview").status_code == 401
        login(owner)
        assert client.get(ROOT + "/catalog").json()["metrics"]
        missing = get("audience", mode="snapshot").json()
        assert missing["complete"] is False and missing["missingDates"] == [day]
        assert missing["summary"] == missing["series"] == []
        assert "asOf" not in missing
        assert get("timeseries", metric="apiCost").status_code == 422
        assert get("timeseries", metric="active", channel="invalid").status_code == 422
        assert get("dashboard/overview", last="2025-01-02").status_code == 422
        assert get("audience", last="2024-12-14", interval="hour").status_code == 422
        assert get("economics", mode="snapshot", interval="hour").status_code == 422
        result = get("dashboard/overview", last="2024-12-14")
        assert result.status_code == 200, result.text
        values = {r["id"]: r["value"] for r in result.json()["summary"]}
        assert (
            values["active"] == 1000
            and values["gross"] == 60000
            and values["net"] == 57000
        )
        assert "arppu" not in values
        assert values["orders"] == 1000 and values["paidOrders"] == 100
        assert values["orderConversion"] == 10
        assert values["paymentRate"] == values["completedPaymentRate"] == 70.59
        assert get(
            "timeseries", metric="active", channel="max", last="2024-12-14"
        ).json()["summary"] == [{"id": "active", "value": 333}]
        for path in ["audience", "delivery", "economics", "funnel"]:
            assert get(path, interval="hour").json()["series"]
        csv = get("export")
        assert csv.headers["content-type"].startswith("text/csv")
        assert csv.text.startswith("period,metric,value") and "gross" in csv.text
        assert refresh("bad").status_code == 401
        a, b = refresh(key), refresh(key)
        assert a.status_code == 200, a.text
        assert a.json() == b.json() and a.json()["rows"] > 0
        assert get("timing").json()["summary"][0]["value"] == 840
        snap = get("dashboard/overview", mode="snapshot").json()
        assert all(item.get("value", 0) is not None for item in snap["summary"])
        vals = {r["id"]: r.get("value") for r in snap["summary"]}
        assert vals["wau"] == vals["mau"] == 116 and "gross" not in vals
        assert snap["complete"] and not snap["missingDates"]
        incomplete = get("audience", mode="snapshot", last="2024-12-02").json()
        assert (
            incomplete["missingDates"] == ["2024-12-02"] and not incomplete["complete"]
        )
        assert len(incomplete["series"]) == 1 and not incomplete["summary"]
        export = get("export", mode="snapshot", last="2024-12-02")
        assert export.headers["X-Metrics-Complete"] == "false"
        assert export.headers["X-Metrics-Missing-Dates"] == "2024-12-02"
        db.execute(
            "update sales.payments set provider_refunded_amount=100 where service_id=%s and order_id='21-1'",
            (service,),
        )
        day = "2024-12-07"
        assert refresh(key).status_code == 200
        assert (
            db.execute(
                "select sum(returned) from metrics.hourly where service_id=%s and client_id=(select client from sample where i=21)",
                (service,),
            ).fetchone()[0]
            == 100
        )
        assert len(MetricsRepository(db).daily(service, "2024-12-01", day, None)) == 2
        db.execute(
            "update metrics.daily set calculation_version=1 where service_id=%s and day=%s",
            (service, day),
        )
        assert not MetricsRepository(db).daily(service, day, day, None)
        outsider = uuid4()
        login(outsider)
        assert client.get(ROOT + "/catalog").status_code == 401
        db.execute(
            "insert into owners.owners(id,email,role) values(%s,%s,'admin')",
            (outsider, f"{outsider}@example.invalid"),
        )
        assert get("dashboard/overview", last="2024-12-14").status_code == 200
        assert get("timing").status_code == 200
        assert get("export").status_code == 200
        db.execute("update owners.owners set role='classic' where id=%s", (outsider,))
        assert get("dashboard/overview", last="2024-12-14").status_code == 404
        assert get("timing").status_code == 404
        assert get("export").status_code == 404
        db.execute("update owners.owners set removed=true where id=%s", (outsider,))
        assert get("dashboard/overview").status_code == 401
        assert client.get(ROOT + "/catalog").status_code == 401


@pytest.mark.parametrize("param", ["channel", "mode", "interval"])
def test_generated_filters_reject_unknown_values(param, issuer, monkeypatch):
    with TestClient(app) as client:
        monkeypatch.setattr(
            app.state.metrics, "active_user", lambda identity: User(identity, "classic")
        )
        client.cookies.set("s1_token", issuer(uuid4()))
        response = client.get(
            ROOT + "/dashboard/overview",
            params={
                "serviceId": str(uuid4()),
                "first": "2024-12-01",
                "last": "2024-12-01",
                param: "invalid",
            },
        )
        assert response.status_code == 422
        assert response.json()["detail"][0]["loc"] == ["query", param]


@pytest.mark.parametrize("value", ["", "invalid!", "YWJj"])
def test_required_public_key(monkeypatch, value):
    monkeypatch.setenv("JWT_PUBLIC_KEY", value)
    with pytest.raises(ValueError, match="JWT_PUBLIC_KEY"), TestClient(app):
        pass


def test_reject_other_signers_and_invalid_subject(issuer):
    claims = {"sub": str(uuid4()), "exp": int(time()) + 600}
    with TestClient(app) as client:
        for bad in (
            jwt.encode(claims, secrets.token_hex(32), algorithm="HS256"),
            jwt.encode(claims, Ed25519PrivateKey.generate(), algorithm="EdDSA"),
            issuer("invalid"),
            issuer(uuid4(), ttl=-1),
        ):
            client.cookies.set("s1_token", bad)
            assert client.get(ROOT + "/catalog").status_code == 401


@pytest.mark.parametrize(
    "key", ["DATABASE_URL", "METRICS_WRITER_URL", "METRICS_JOB_KEY"]
)
def test_missing_settings_fail_startup(issuer, monkeypatch, key):
    monkeypatch.delenv(key)
    with pytest.raises(ValueError, match=key), TestClient(app):
        pass


def test_readiness_and_error_boundaries(issuer, monkeypatch):
    def offline():
        raise ConnectionError("private diagnostic")

    def unexpected(*args):
        raise ValueError("private diagnostic")

    with TestClient(app) as client:
        monkeypatch.setattr(app.state.metrics.db, "check_ready", offline)
        assert client.get("/healthz").status_code == 200
        assert client.get("/readyz").status_code == 503
        monkeypatch.setattr(app.state.metrics, "active_user", unexpected)
        client.cookies.set("s1_token", issuer(uuid4()))
        result = client.get(ROOT + "/catalog")
        assert result.status_code == 500
        assert "private diagnostic" not in result.text


def test_snapshot_is_independent_of_report_timeouts_and_request_rate(
    issuer, monkeypatch
):
    from psycopg_pool import PoolTimeout

    def slow(*args):
        raise PoolTimeout

    with TestClient(app) as client:
        service = app.state.metrics
        monkeypatch.setattr(
            service, "active_user", lambda identity: User(identity, "classic")
        )
        monkeypatch.setattr(service, "read", slow)
        monkeypatch.setattr(service, "refresh", lambda *_: 1)
        client.cookies.set("s1_token", issuer(uuid4()))
        for _ in range(6):
            params = {
                "serviceId": str(uuid4()),
                "first": "2024-12-01",
                "last": "2024-12-01",
            }
            assert (
                client.get(ROOT + "/dashboard/overview", params=params).status_code
                == 503
            )
        client.cookies.clear()
        for _ in range(100):
            response = client.post(
                "/internal/metrics/snapshot",
                params={"serviceId": str(uuid4()), "day": "2024-12-01"},
                headers={"X-Metrics-Key": "test-job"},
            )
            assert response.status_code == 200


def test_realtime_partial_day_even_when_empty(issuer, monkeypatch):
    from datetime import UTC, datetime

    with TestClient(app) as client:
        service = app.state.metrics
        monkeypatch.setattr(
            service, "active_user", lambda identity: User(identity, "classic")
        )
        monkeypatch.setattr(
            service,
            "read",
            lambda *_: ([], datetime(2024, 12, 1, 21, tzinfo=UTC), {}, []),
        )
        client.cookies.set("s1_token", issuer(uuid4()))
        params = {
            "serviceId": str(uuid4()),
            "first": "2024-12-01",
            "last": "2024-12-02",
        }
        data = client.get(ROOT + "/dashboard/overview", params=params).json()
        assert data["complete"] is False
        assert data["partialDates"] == ["2024-12-02"] and data["missingDates"] == []
        assert (
            client.get(ROOT + "/export", params=params).headers[
                "X-Metrics-Partial-Dates"
            ]
            == "2024-12-02"
        )
