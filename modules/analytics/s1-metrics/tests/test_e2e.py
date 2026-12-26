import csv
import io
import secrets
import socket
from threading import Thread
from time import monotonic, sleep, time
from uuid import uuid4

import httpx
import jwt
import psycopg
import pytest
import uvicorn

from main import app

pytestmark = pytest.mark.e2e
ROOT = "/api/metrics"


@pytest.fixture
def backend(temporary_dsn, santa, monkeypatch):
    with psycopg.connect(temporary_dsn) as conn:
        owner, service, stamp = santa(conn)
    secret, job = secrets.token_hex(32), secrets.token_hex(32)
    monkeypatch.setenv("DATABASE_URL", temporary_dsn)
    monkeypatch.setenv("METRICS_WRITER_URL", temporary_dsn)
    monkeypatch.setenv("JWT_SECRET", secret)
    monkeypatch.setenv("METRICS_JOB_KEY", job)

    def token(identity):
        return jwt.encode(
            {"sub": str(identity), "exp": int(time()) + 300}, secret, algorithm="HS256"
        )

    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
        server = uvicorn.Server(uvicorn.Config(app, log_level="warning", ws="none"))
        thread = Thread(target=server.run, kwargs={"sockets": [sock]}, daemon=True)
        thread.start()
        try:
            deadline = monotonic() + 10
            while not server.started:
                assert thread.is_alive() and monotonic() < deadline, (
                    "Uvicorn failed to start"
                )
                sleep(0.02)
            with httpx.Client(
                base_url=f"http://127.0.0.1:{port}", trust_env=False, timeout=15
            ) as client:
                day = stamp.date().isoformat()
                params = {"serviceId": str(service), "first": day, "last": day}
                yield client, params, token(owner), token(uuid4()), job
        finally:
            server.should_exit = True
            thread.join(timeout=10)
            assert not thread.is_alive()


def test_dashboard_and_csv(backend):
    client, params, token, other, _ = backend
    url = ROOT + "/dashboard/overview"
    assert client.get(url, params=params).status_code == 401
    client.cookies.set("s1_token", token)
    catalog = client.get(ROOT + "/catalog").raise_for_status().json()["metrics"]
    live = {m["id"] for m in catalog if m["available"] and m["mode"] == "realtime"}
    params["last"] = "2024-12-14"
    response = client.get(url, params=params).raise_for_status()
    assert "no-store" in response.headers["cache-control"]
    report = response.json()
    assert report["serviceId"] == params["serviceId"]
    assert report["mode"] == "realtime"
    values = {item["id"]: item.get("value") for item in report["summary"]}
    assert values.keys() == live
    assert values["active"] == 1000 and values["net"] == 57000
    exported = client.get(ROOT + "/export", params=params).raise_for_status()
    rows = list(csv.DictReader(io.StringIO(exported.text)))
    assert (
        sum(float(r["value"]) for r in rows if r["metric"] == "gross")
        == values["gross"]
        == 60000
    )
    client.cookies.set("s1_token", other)
    assert client.get(url, params=params).status_code == 404
    assert client.get(ROOT + "/export", params=params).status_code == 404


def test_scheduler_to_dashboard(backend):
    client, params, token, _, job = backend
    client.cookies.set("s1_token", token)

    def snapshot():
        return client.get(
            ROOT + "/dashboard/overview", params={**params, "mode": "snapshot"}
        )

    def refresh(key):
        return client.post(
            ROOT + "/internal/snapshot",
            params={"serviceId": params["serviceId"], "day": params["first"]},
            headers={"X-Metrics-Key": key},
        )

    assert refresh("wrong").status_code == 401
    assert snapshot().status_code == 409
    client.cookies.clear()
    first = refresh(job).raise_for_status().json()
    assert first["rows"] > 0 and first["day"] == params["first"]
    client.cookies.set("s1_token", token)
    report = snapshot().raise_for_status().json()
    assert report["mode"] == "snapshot"
    values = {item["id"]: item.get("value") for item in report["summary"]}
    assert values["wau"] == values["mau"] == 116
    assert values["median"] == 840 and "gross" not in values
    assert refresh(job).raise_for_status().json() == first
    repeated = snapshot().raise_for_status().json()
    assert repeated["summary"] == report["summary"]
    assert repeated["asOf"] != report["asOf"]
