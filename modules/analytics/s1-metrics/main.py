import csv
import logging
import os
import secrets
from collections import OrderedDict, deque
from contextlib import asynccontextmanager
from contextvars import ContextVar
from io import StringIO
from time import monotonic
from uuid import UUID

import jwt
import psycopg
import uvicorn
from catalog import CATALOG
from fastapi import Depends, FastAPI, HTTPException, Request, Response
from load_guard import LoadGuard
from metrics_service import MetricsService, MissingSnapshot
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
        yield
    finally:
        request_context.reset(token)


@asynccontextmanager
async def lifespan(app):
    db = Database(os.getenv("DATABASE_URL"), os.getenv("METRICS_WRITER_URL"))
    app.state.metrics = MetricsService(db)
    app.state.limits = OrderedDict()
    app.state.guard = LoadGuard()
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


def owner():
    key = os.getenv("JWT_SECRET")
    cookie = request_context.get().cookies.get(
        os.getenv("AUTH_COOKIE_NAME", "s1_token")
    )
    if cookie and not key:
        raise HTTPException(503, "Не настроена проверка входа владельца.")
    if cookie:
        try:
            claims = jwt.decode(
                cookie, key, algorithms=["HS256"], options={"require": ["exp", "sub"]}
            )
            identity = UUID(claims["sub"])
            if identity.int:
                return identity
        except (
            jwt.InvalidTokenError,
            ValueError,
            TypeError,
            AttributeError,
            OverflowError,
        ):
            pass
    raise HTTPException(401, "Требуется вход")


async def execute(fn, *args):
    try:
        guard = request_context.get().app.state.guard
        return await guard.run(fn, args, run_in_threadpool)
    except PermissionError:
        raise HTTPException(404, "Сервис недоступен")
    except MissingSnapshot:
        raise HTTPException(409, "Снимок за выбранные дни ещё не готов")
    except ValueError as exc:
        raise HTTPException(422, str(exc))
    except (psycopg.Error, PoolTimeout, TooManyRequests, ConnectionError) as exc:
        logging.getLogger(__name__).warning(
            "Metrics unavailable (%s)", type(exc).__name__
        )
        raise HTTPException(503, "Аналитика временно недоступна")


class MetricsApi(BaseMetricsApi):
    async def get_metrics_info(self):
        return ServiceInfoDto(service="s1-metrics", env=os.getenv("S1_ENV", "local"))

    async def get_metrics_catalog(self):
        owner()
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
        identity = owner()
        throttle(identity, 30)
        service = request_context.get().app.state.metrics
        ids, stamp, total, rows = await execute(
            service.read,
            identity,
            service_id,
            first,
            last,
            channel or "all",
            mode or "realtime",
            interval or "day",
            section,
            metric,
        )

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
            headers={"Content-Disposition": "attachment; filename=metrics.csv"},
        )

    async def refresh_metrics_snapshot(self, service_id, day, x_metrics_key):
        secret = os.getenv("METRICS_JOB_KEY")
        if not secret or not secrets.compare_digest(
            secret.encode(), x_metrics_key.encode()
        ):
            raise HTTPException(401, "Неверный ключ планировщика")
        throttle("snapshot", 60)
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
@app.get("/readyz")
def health():
    return {"status": "ok"}


if __name__ == "__main__":
    uvicorn.run(app, host="0.0.0.0", port=int(os.getenv("PORT", "8080")))
