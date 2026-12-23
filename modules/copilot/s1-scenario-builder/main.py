import logging
import os
from contextvars import ContextVar
from copy import deepcopy
from uuid import UUID

import uvicorn
from fastapi import Depends, FastAPI, Request
from fastapi.responses import JSONResponse
from starlette.concurrency import run_in_threadpool
from uvicorn.config import LOGGING_CONFIG

from s1_scenario_builder_api.apis.scenario_builder_api import router
from s1_scenario_builder_api.apis.scenario_builder_api_base import BaseScenarioBuilderApi
from s1_scenario_builder_api.models.copilot_session_page_dto import CopilotSessionPageDto
from s1_scenario_builder_api.models.service_info_dto import ServiceInfoDto

SERVICE_NAME = "s1-scenario-builder"


class ProbeAccessFilter(logging.Filter):
    def filter(self, record: logging.LogRecord) -> bool:
        args = record.args
        if isinstance(args, tuple) and len(args) == 5 and isinstance(args[2], str):
            path = args[2].partition("?")[0]
            return path not in ("/healthz", "/readyz")
        return True


logging.getLogger("uvicorn.access").addFilter(ProbeAccessFilter())

# Generated handlers pass only OpenAPI parameters to the implementation.
api_request = ContextVar[Request]("api_request")


async def bind_request(request: Request):
    token = api_request.set(request)
    try:
        yield
    finally:
        api_request.reset(token)


class ScenarioBuilderApi(BaseScenarioBuilderApi):
    async def get_scenario_builder_info(self) -> ServiceInfoDto:
        return ServiceInfoDto(service=SERVICE_NAME, env=os.getenv("S1_ENV", "local"))

    async def list_copilot_sessions(self, service_id: UUID, page: int = 0, size: int = 20):
        request = api_request.get()
        data = await run_in_threadpool(request.app.state.sessions.list_sessions, request, service_id, page, size)
        result = CopilotSessionPageDto.model_validate(data)
        return JSONResponse(result.model_dump(mode="json", by_alias=True), headers={"Cache-Control": "no-store"})


app = FastAPI(title=SERVICE_NAME, docs_url=None, redoc_url=None, openapi_url=None)
app.include_router(router, dependencies=[Depends(bind_request)])

from chat_api import router as chat_router

app.include_router(chat_router)


@app.get("/healthz")
@app.get("/readyz")
async def health() -> dict[str, str]:
    return {"status": "ok"}


if __name__ == "__main__":
    host = "127.0.0.1" if os.getenv("S1_ENV", "local") == "local" else "0.0.0.0"
    log_config = deepcopy(LOGGING_CONFIG)
    for formatter in log_config["formatters"].values():
        formatter["fmt"] = "%(asctime)s " + formatter["fmt"]
    log_config["loggers"]["scenario_builder"] = {
        "handlers": ["default"], "level": "INFO", "propagate": False,
    }
    uvicorn.run(app, host=host, port=int(os.getenv("PORT", "8080")), log_config=log_config)
