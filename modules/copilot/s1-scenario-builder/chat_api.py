import json
import logging
import os
from contextlib import asynccontextmanager
from pathlib import Path
from uuid import UUID, uuid4

import httpx
from anyio import CapacityLimiter, to_thread
from dotenv import load_dotenv
from fastapi import APIRouter, HTTPException, Request, Response
from fastapi.responses import FileResponse
from pydantic import BaseModel, Field, SecretStr
from starlette.concurrency import run_in_threadpool

from agent import Agent, Record, Text, TimewebModerationError, timeweb_session
from session_store import SessionStore, parse_public_key, session_pool
from workflow_blocks import (
    SERVICE_SETTINGS, configuration_fields, configuration_form, credential_fields, review_build,
    update_build_settings, validate_settings,
)

logger = logging.getLogger("scenario_builder.beta")
root = Path(__file__).resolve().parent
load_dotenv(root / ".env")


@asynccontextmanager
async def lifespan(app):
    app.state.jwt_public_key = parse_public_key(os.getenv("JWT_PUBLIC_KEY", ""))
    # Long provider calls must not consume the workers used for short API requests.
    app.state.copilot_workers = CapacityLimiter(int(os.getenv("COPILOT_MAX_PARALLEL_TURNS", "40")))
    with session_pool() as pool:
        app.state.sessions = SessionStore(Session, pool)
        yield


router = APIRouter(prefix="/api/scenario-builder", lifespan=lifespan)
TRACE_TOOLS = {
    "ask_owner", "save_specification", "validate_specification", "build_workflow_blocks", "save_workflow_blocks", "validate_workflow_blocks",
}
MAX_VOICE_BYTES = 10 * 1024 * 1024
VOICE_FILE_NAMES = {
    "audio/webm": "voice.webm",
    "audio/mp4": "voice.mp4",
    "audio/wav": "voice.wav",
}


def pipeline_trace(history, dialog):
    trace = []
    pending = {}
    user_messages = [m for m in dialog if m["role"] == "user"]
    turns = iter(i for i, m in enumerate(user_messages, 1) if "error_code" not in m)
    turn = 0
    for item in history:
        if item.get("role") == "user":
            turn = next(turns)
        elif item.get("type") == "function_call" and item["name"] in TRACE_TOOLS:
            try:
                arguments = json.loads(item["arguments"])
            except (ValueError, TypeError):
                arguments = item.get("arguments")
            event = {"turn": turn, "tool": item["name"], "arguments": arguments, "result": None}
            trace.append(event)
            pending[item["call_id"]] = event
        elif item.get("type") == "function_call_output":
            event = pending.pop(item["call_id"], None)
            if event is not None:
                event["result"] = json.loads(item["output"])
    return trace


class ServiceContext(Record):
    serviceId: UUID
    userId: UUID


class PublishRequest(Record):
    revision: int = Field(ge=1)


class Session:
    def __init__(self, context: ServiceContext | None = None):
        self.id = uuid4()
        self.context = context
        self.agent = Agent(respond)
        self.incomplete_messages = []
        self.replayed = False

    @classmethod
    def from_storage(cls, row):
        context = ServiceContext(serviceId=row["service_id"], userId=row["owner_id"]) if row["service_id"] else None
        session = cls(context)
        session.id = row["id"]
        return session

    def apply_credential_status(self, configured):
        self.agent.http_credentials = frozenset(configured)
        self.agent.workflow_builds = {
            key: review_build({**build, "http_credentials": self.agent.http_credentials})
            for key, build in self.agent.workflow_builds.items()
        }

    def refresh_credentials(self, request):
        if self.context is None or not owner_cookies(request) or not any(
            credential_fields(block) for build in self.agent.workflow_builds.values() for block in build["blocks"]
        ):
            return
        try:
            with httpx.Client(timeout=5, trust_env=False, cookies=owner_cookies(request)) as client:
                response = client.get(credential_url(self.context))
            if response.status_code == 200:
                refs = response.json()
                self.apply_credential_status({(entry["origin"], entry["name"]) for entry in refs})
        except (httpx.RequestError, httpx.InvalidURL, ValueError, TypeError, KeyError):
            return

    def snapshot(self):
        builds = [
            self.agent.workflow_builds.get(workflow.workflow_id)
            for workflow in self.agent.specification.workflows
        ] if self.agent.specification else []
        dialog = list(self.agent.dialog)
        for index, message in reversed(self.incomplete_messages):
            dialog.insert(index, message)
        return {
            "id": self.id,
            "context": self.context,
            "dialog": dialog,
            "specification": self.agent.specification,
            "revision": self.agent.revision,
            "validation": self.agent.validation,
            "trace": pipeline_trace(self.agent.history, dialog),
            "workflow_blocks": [build["blocks"] if build else None for build in builds],
            "workflow_builds": [build["summary"] if build else None for build in builds],
            "service_settings": sorted({
                SERVICE_SETTINGS[block["type"]]
                for build in builds if build
                for block in build["blocks"]
                if block["type"] in SERVICE_SETTINGS
            }),
            "workflow_configuration": [
                {"id": build["id"], "blocks": configuration_form(
                    build, os.getenv("S1_ENV", "local") == "local", self.context is not None,
                )} if build else None
                for build in builds
            ],
        }


def owner_cookies(request):
    name = os.getenv("AUTH_COOKIE_NAME", "s1_token")
    value = request.cookies.get(name)
    return {name: value} if value else {}


def credential_url(context):
    engine_url = os.getenv("WORKFLOW_ENGINE_URL", "http://s1-workflow-engine").strip().rstrip("/")
    return f"{engine_url}/api/workflow-engine/services/{context.serviceId}/http-credentials"


def save_http_credentials(session, cookies, origin, values):
    if session.context is None:
        raise HTTPException(409, "Откройте Copilot в контексте сервиса.")
    if not cookies:
        raise HTTPException(401, "Войдите как владелец сервиса.")
    try:
        with httpx.Client(timeout=5, trust_env=False, cookies=cookies) as client:
            response = client.put(credential_url(session.context), json={"origin": origin, "values": values})
    except (httpx.RequestError, httpx.InvalidURL):
        raise HTTPException(503, "Хранилище ключей недоступно.") from None
    if response.status_code in (401, 403, 404):
        raise HTTPException(response.status_code, "Хранилище доступно владельцу выбранного сервиса.")
    if response.status_code == 400:
        raise HTTPException(422, "Проверьте формат ключа API.")
    if response.status_code != 204:
        raise HTTPException(503, "Не удалось сохранить ключ API.")


def respond(*args, **kwargs):
    with timeweb_session() as provider:
        return provider.respond(*args, **kwargs)


def transcribe(audio, filename, content_type):
    with timeweb_session() as provider:
        return provider.transcribe(audio, filename, content_type)


class Message(BaseModel):
    text: Text


class IntegrationSettings(Record):
    build_id: UUID
    block_id: Text
    values: dict[str, str]


@router.get("/")
def home():
    return FileResponse(root / "beta.html")


@router.get("/assets/mermaid.tiny.js", include_in_schema=False)
def mermaid_asset():
    asset = root / "mermaid.tiny.js"
    if not asset.is_file():
        asset = root / "node_modules/@mermaid-js/tiny/dist/mermaid.tiny.js"
    if not asset.is_file():
        raise HTTPException(404, "Mermaid is not installed. Run npm ci in the scenario builder directory.")
    return FileResponse(asset, media_type="application/javascript")


@router.post("/sessions")
def create_session(request: Request, response: Response, context: ServiceContext | None = None):
    return request.app.state.sessions.create(context, request, response).snapshot()


@router.get("/sessions/{session_id}")
def get_session(session_id: UUID, request: Request):
    return request.app.state.sessions.get(session_id, request).snapshot()


@router.post("/sessions/{session_id}/workflows/{workflow_index}/configuration")
async def save_configuration(session_id: UUID, workflow_index: int, request: Request):
    try:
        data = IntegrationSettings.model_validate(await request.json())
    except ValueError:
        raise HTTPException(422, "Проверьте формат настроек интеграции.") from None
    return await run_in_threadpool(configure_workflow, session_id, workflow_index, data, request)


def configure_workflow(session_id, workflow_index, data, request):
    with request.app.state.sessions.operation(session_id, request, "configuration") as session:
        agent = session.agent
        workflows = agent.specification.workflows if agent.specification else []
        if not 0 <= workflow_index < len(workflows):
            raise HTTPException(404, "Сценарий не найден.")
        key = workflows[workflow_index].workflow_id
        build = agent.workflow_builds.get(key)
        if not build or build["id"] != str(data.build_id):
            raise HTTPException(409, "Черновик обновился. Откройте текущую версию и повторите ввод.")
        if data.block_id not in build["configuration"]:
            raise HTTPException(404, "Настройки этого блока недоступны.")
        block = next(block for block in build["blocks"] if block["id"] == data.block_id)
        refs = credential_fields(block)
        if data.values.keys() - (configuration_fields(block).keys() | refs.keys()):
            raise HTTPException(422, "В форме есть неизвестный параметр.")
        private_values = {name: value.strip() for name, value in data.values.items() if name in refs and value.strip()}
        public_values = {name: value for name, value in data.values.items() if name not in refs}
        values, errors = validate_settings(block, public_values, os.getenv("S1_ENV", "local") == "local")
        for field, value in private_values.items():
            if len(value.encode("utf-8")) > 2048 or any(ord(char) < 32 or ord(char) == 127 for char in value):
                errors[field] = "Проверьте формат ключа API."
        if errors:
            raise HTTPException(422, {"message": "Проверьте выделенные поля.", "fields": errors})
        if not values and not private_values:
            raise HTTPException(422, "Введите хотя бы один параметр.")
        configured = set()
        if private_values:
            origin = refs[next(iter(private_values))][0]
            credentials = {refs[field][1]: value for field, value in private_values.items()}
            save_http_credentials(session, owner_cookies(request), origin, credentials)
            configured.update((origin, name) for name in credentials)
        if values:
            agent.workflow_builds = {
                **agent.workflow_builds, key: update_build_settings(build, data.block_id, values),
            }
        if configured:
            session.apply_credential_status(agent.http_credentials | configured)
        return session.snapshot()


@router.post("/sessions/{session_id}/publish")
def publish_workflows(session_id: UUID, data: PublishRequest, request: Request):
    with request.app.state.sessions.operation(session_id, request, "publish") as session:
        context = session.context
        if context is None:
            raise HTTPException(409, "Создайте диалог с выбранным сервисом.")
        validator_url = os.getenv("WORKFLOW_VALIDATOR_URL", "").strip().rstrip("/")
        if not validator_url:
            raise HTTPException(503, "Адрес валидатора сценариев не настроен.")
        agent = session.agent
        if data.revision != agent.revision or not agent.ready:
            raise HTTPException(409, "Спецификация обновилась или ещё не проверена.")

        results = []
        with httpx.Client(timeout=15.0, cookies=owner_cookies(request)) as client:
            for workflow in agent.specification.workflows:
                build = agent.workflow_builds.get(workflow.workflow_id)
                result = {"workflowId": workflow.workflow_id, "title": workflow.title}
                if not build or build["summary"]["status"] != "ready":
                    results.append({**result, "status": "skipped", "message": "Граф ещё не готов."})
                    continue
                if any(isinstance(value, SecretStr) for fields in build["settings"].values()
                       for value in fields.values()):
                    results.append({
                        **result, "status": "skipped",
                        "message": "Этот граф требует секретных настроек из локальной сессии.",
                    })
                    continue
                blocks = [
                    {"id": block["id"], "type": block["type"],
                     "metadata": json.dumps(block["metadata"], ensure_ascii=False)}
                    for block in build["blocks"]
                ]
                url = f"{validator_url}/api/workflow-validator/workflow/{workflow.workflow_id}/graph"
                try:
                    response = client.put(
                        url, params={"userId": str(context.userId)},
                        json={"serviceId": str(context.serviceId), "blocks": blocks},
                    )
                except (httpx.RequestError, httpx.InvalidURL) as error:
                    logger.warning("Workflow publication failed workflow=%s error=%s", workflow.workflow_id,
                                   type(error).__name__)
                    results.append({**result, "status": "failed", "message": "Валидатор недоступен."})
                    continue
                if response.status_code != 200:
                    logger.warning("Workflow publication rejected workflow=%s status=%s", workflow.workflow_id,
                                   response.status_code)
                    results.append({
                        **result, "status": "failed",
                        "message": f"Валидатор отклонил публикацию (HTTP {response.status_code}).",
                    })
                    continue
                results.append({**result, "status": "published"})
        return {"results": results}


@router.post("/sessions/{session_id}/voice")
async def transcribe_voice(session_id: UUID, request: Request):
    await run_in_threadpool(request.app.state.sessions.authorize, session_id, request)
    content_type = request.headers.get("content-type", "").partition(";")[0].strip().lower()
    filename = VOICE_FILE_NAMES.get(content_type)
    if filename is None:
        raise HTTPException(415, "Этот формат записи не поддерживается.")
    length = request.headers.get("content-length", "")
    if length.isdecimal() and int(length) > MAX_VOICE_BYTES:
        raise HTTPException(413, "Запись больше 10 МБ. Сделайте более короткую запись.")
    audio = bytearray()
    async for chunk in request.stream():
        if len(audio) + len(chunk) > MAX_VOICE_BYTES:
            raise HTTPException(413, "Запись больше 10 МБ. Сделайте более короткую запись.")
        audio.extend(chunk)
    if not audio:
        raise HTTPException(422, "Запись пуста. Попробуйте ещё раз.")
    try:
        transcript = await to_thread.run_sync(
            transcribe, bytes(audio), filename, content_type, limiter=request.app.state.copilot_workers,
        )
    except TimewebModerationError:
        raise HTTPException(422, "Timeweb отклонил аудиозапись.") from None
    except RuntimeError as error:
        logger.warning("Voice transcription failed session=%s error=%s", session_id, error)
        raise HTTPException(502, "Не удалось распознать запись. " + str(error)) from None
    return {"text": transcript}


@router.post("/sessions/{session_id}/messages")
async def send_message(session_id: UUID, message: Message, request: Request):
    return await to_thread.run_sync(
        process_message, session_id, message.text, request, limiter=request.app.state.copilot_workers,
    )


def process_message(session_id, text, request):
    with request.app.state.sessions.operation(session_id, request, "message", text) as session:
        if session.replayed:
            return session.snapshot()
        agent = session.agent
        history_size = len(agent.history)
        try:
            agent.turn(text)
        except RuntimeError as error:
            tools = [
                item.get("name") for item in agent.history[history_size:]
                if item.get("type") == "function_call"
            ]
            logger.warning("Chat turn failed session=%s tools=%s error=%s", session_id, tools, error)
            if isinstance(error, TimewebModerationError):
                raise HTTPException(422, "Timeweb отклонил реплику при проверке модерацией. Переформулируй сообщение и отправь снова.") from error
            raise HTTPException(502, str(error)) from error
        session.refresh_credentials(request)
        return session.snapshot()
