import csv
import logging
import os
import secrets
from collections import OrderedDict, deque
from contextlib import asynccontextmanager
from contextvars import ContextVar
from io import StringIO
from time import monotonic

import psycopg
import uvicorn
from access import InactiveUser
from auth import authenticated_id, parse_public_key
from catalog import CATALOG
from fastapi import Depends, FastAPI, HTTPException, Request, Response
from load_guard import LoadGuard, ReadGuards
from metrics_service import InvalidRequest, MetricsService, coverage
from psycopg.conninfo import conninfo_to_dict
from psycopg_pool import PoolTimeout, TooManyRequests
from repository import Database
from s1_metrics_api.apis.metrics_api import router
from s1_metrics_api.apis.metrics_api_base import BaseMetricsApi
from s1_metrics_api.models.metrics_catalog_dto import MetricsCatalogDto
from s1_metrics_api.models.metrics_refresh_dto import MetricsRefreshDto
from s1_metrics_api.models.metrics_report_dto import MetricsReportDto
from s1_metrics_api.models.service_info_dto import ServiceInfoDto
from starlette.concurrency import run_in_threadpool

request_context = ContextVar("metrics_request")


async def bind_request(request: Request):
    token = request_context.set(request)
    try:
        if request.scope["route"].path not in {
            "/api/metrics/info",
            "/internal/metrics/snapshot",
        }:
            identity = authenticated_id(request)
            throttle(identity, request.app.state.requests_per_minute)
            request.state.user = await execute(
                request.app.state.metrics.active_user,
                identity,
                identity=identity,
                login=True,
            )
        yield
    finally:
        request_context.reset(token)


@asynccontextmanager
async def lifespan(app):
    app.state.jwt_public_key = parse_public_key(os.getenv("JWT_PUBLIC_KEY", ""))
    for key in ("DATABASE_URL", "METRICS_WRITER_URL", "METRICS_JOB_KEY"):
        if not os.getenv(key, "").strip():
            raise ValueError(f"{key} is required")
    for key in ("DATABASE_URL", "METRICS_WRITER_URL"):
        try:
            conninfo_to_dict(os.environ[key])
        except psycopg.Error:
            raise ValueError(f"{key} is invalid") from None
    app.state.job_key = os.environ["METRICS_JOB_KEY"].encode()
    app.state.requests_per_minute = int(os.getenv("METRICS_REQUESTS_PER_MINUTE", "30"))
    if app.state.requests_per_minute < 1:
        raise ValueError("METRICS_REQUESTS_PER_MINUTE must be positive")
    db = Database(os.environ["DATABASE_URL"], os.environ["METRICS_WRITER_URL"])
    app.state.metrics = MetricsService(db)
    app.state.limits = OrderedDict()
    app.state.read_guards = ReadGuards()
    app.state.jobs = LoadGuard(capacity=1)
    try:
        yield
    finally:
        db.close()


def throttle(key, maximum):
    limits = request_context.get().app.state.limits
    now = monotonic()
    hits = limits.setdefault(key, deque())
    limits.move_to_end(key)
    if len(limits) > 4096:
        limits.popitem(last=False)
    while hits and hits[0] <= now - 60:
        hits.popleft()
    if len(hits) >= maximum:
        raise HTTPException(
            429, "Слишком много запросов", headers={"Retry-After": "60"}
        )
    hits.append(now)


async def execute(fn, *args, identity=None, login=False):
    state = request_context.get().app.state
    try:
        if identity is None:
            return await state.jobs.run(fn, args, run_in_threadpool)
        return await state.read_guards.run(identity, login, fn, args, run_in_threadpool)
    except InactiveUser:
        raise HTTPException(401, "Требуется вход") from None
    except PermissionError:
        raise HTTPException(404, "Сервис недоступен")
    except InvalidRequest as exc:
        raise HTTPException(422, str(exc))
    except (psycopg.Error, PoolTimeout, TooManyRequests, ConnectionError) as exc:
        logging.getLogger(__name__).warning(
            "Operation %s unavailable: %s SQLSTATE=%s",
            fn.__name__,
            type(exc).__name__,
            getattr(exc, "sqlstate", None),
        )
        raise HTTPException(503, "Аналитика временно недоступна") from None
    except ValueError:
        logging.getLogger(__name__).exception(
            "Invalid internal value in %s", fn.__name__
        )
        raise HTTPException(500, "Ошибка обработки данных") from None


class MetricsApi(BaseMetricsApi):
    async def get_metrics_info(self):
        return ServiceInfoDto(service="s1-metrics", env=os.getenv("S1_ENV", "local"))

    async def get_metrics_catalog(self):
        return MetricsCatalogDto(
            metrics=[
                {
                    "id": k,
                    "name": d.name,
                    "unit": d.unit,
                    "mode": d.mode,
                    "available": d.available,
                }
                for k, d in CATALOG.items()
            ]
        )

    async def _read(
        self, service_id, first, last, channel, mode, interval, section, metric=None
    ):
        request = request_context.get()
        ids, stamp, total, rows = await execute(
            request.app.state.metrics.read,
            request.state.user,
            service_id,
            first,
            last,
            channel or "all",
            mode or "realtime",
            interval or "day",
            section,
            metric,
            identity=request.state.user.id,
        )
        missing, partial = coverage(first, last, mode, stamp, rows)

        def values(row):
            return (
                [
                    {
                        "id": k,
                        "value": float(row[k]) if row.get(k) is not None else None,
                    }
                    for k in ids
                ]
                if row
                else []
            )

        return MetricsReportDto(
            serviceId=service_id,
            mode=mode or "realtime",
            asOf=stamp,
            complete=not (missing or partial),
            missingDates=missing,
            partialDates=partial,
            summary=values(total),
            series=[{"period": r["period"], "values": values(r)} for r in rows],
        )

    async def get_metrics_overview(
        self, service_id, first, last, channel, mode, interval
    ):
        return await self._read(
            service_id, first, last, channel, mode, interval, "overview"
        )

    async def get_metrics_timeseries(
        self, service_id, first, last, metric, channel, mode, interval
    ):
        return await self._read(
            service_id, first, last, channel, mode, interval, "overview", metric
        )

    async def get_metrics_audience(
        self, service_id, first, last, channel, mode, interval
    ):
        return await self._read(
            service_id, first, last, channel, mode, interval, "audience"
        )

    async def get_metrics_economics(
        self, service_id, first, last, channel, mode, interval
    ):
        return await self._read(
            service_id, first, last, channel, mode, interval, "economics"
        )

    async def get_metrics_delivery(self, service_id, first, last, channel, interval):
        return await self._read(
            service_id, first, last, channel, "realtime", interval, "delivery"
        )

    async def get_metrics_funnel(self, service_id, first, last, channel, interval):
        return await self._read(
            service_id, first, last, channel, "realtime", interval, "funnel"
        )

    async def get_metrics_timing(
        self,
        service_id,
        first,
        last,
        channel,
    ):
        return await self._read(
            service_id, first, last, channel, "snapshot", "day", "timing"
        )

    async def get_metrics_export(
        self, service_id, first, last, channel, mode, interval
    ):
        report = await self._read(
            service_id, first, last, channel, mode, interval, "overview"
        )
        out = StringIO()
        writer = csv.writer(out)
        writer.writerow(["period", "metric", "value"])
        for point in report.series:
            for item in point.values:
                writer.writerow([point.period.isoformat(), item.id, item.value])
        return Response(
            out.getvalue(),
            media_type="text/csv",
            headers={
                "Content-Disposition": "attachment; filename=metrics.csv",
                "X-Metrics-Complete": str(report.complete).lower(),
                "X-Metrics-Missing-Dates": ",".join(map(str, report.missing_dates)),
                "X-Metrics-Partial-Dates": ",".join(map(str, report.partial_dates)),
            },
        )

    async def refresh_metrics_snapshot(self, service_id, day, x_metrics_key):
        secret = request_context.get().app.state.job_key
        if not secrets.compare_digest(secret, x_metrics_key.encode()):
            raise HTTPException(401, "Неверный ключ планировщика")
        rows = await execute(
            request_context.get().app.state.metrics.refresh, service_id, day
        )
        return MetricsRefreshDto(day=day, rows=rows)


app = FastAPI(
    title="s1-metrics",
    docs_url=None,
    redoc_url=None,
    openapi_url=None,
    lifespan=lifespan,
)
# The contract omits undefined numbers, e.g. retention without a cohort.
for route in router.routes:
    if getattr(route, "response_model", None) is MetricsReportDto:
        route.response_model_exclude_none = True
app.include_router(router, dependencies=[Depends(bind_request)])


@app.middleware("http")
async def private_responses(request, call_next):
    response = await call_next(request)
    response.headers["Cache-Control"] = "private, no-store"
    return response


@app.get("/healthz")
def health():
    return {"status": "ok"}


@app.get("/readyz")
def ready(request: Request):
    try:
        request.app.state.metrics.db.check_ready()
    except (psycopg.Error, PoolTimeout, TooManyRequests, ConnectionError) as exc:
        logging.getLogger(__name__).warning("Readiness failed: %s", type(exc).__name__)
        raise HTTPException(503, "Аналитика временно недоступна") from None
    return {"status": "ok"}


if __name__ == "__main__":
    uvicorn.run(app, host="0.0.0.0", port=int(os.getenv("PORT", "8080")))
