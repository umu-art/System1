import logging
import os
from copy import deepcopy

import uvicorn
from fastapi import FastAPI
from uvicorn.config import LOGGING_CONFIG

from s1_scenario_builder_api.apis.scenario_builder_api import router
from s1_scenario_builder_api.apis.scenario_builder_api_base import BaseScenarioBuilderApi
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


class ScenarioBuilderApi(BaseScenarioBuilderApi):
    async def get_scenario_builder_info(self) -> ServiceInfoDto:
        return ServiceInfoDto(service=SERVICE_NAME, env=os.getenv("S1_ENV", "local"))


app = FastAPI(title=SERVICE_NAME, docs_url=None, redoc_url=None, openapi_url=None)
app.include_router(router)

env = os.getenv("S1_ENV", "local")
if env in ("local", "stage"):
    from chat_api import router as chat_router

    app.include_router(chat_router, prefix="/api/scenario-builder" if env == "stage" else "")


@app.get("/healthz")
@app.get("/readyz")
def health() -> dict[str, str]:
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
