import json
import logging
import os
from pathlib import Path
from threading import Lock
from uuid import UUID, uuid4

import httpx
from dotenv import load_dotenv
from fastapi import APIRouter, HTTPException, Request
from fastapi.responses import FileResponse
from pydantic import BaseModel, Field, SecretStr
from starlette.concurrency import run_in_threadpool

from agent import Agent, Record, Text, TimewebModerationError, timeweb_session
from workflow_blocks import (
    SERVICE_SETTINGS, configuration_fields, configuration_form, credential_fields, review_build,
    update_build_settings, validate_settings,
)

logger = logging.getLogger("scenario_builder.beta")
router = APIRouter()
root = Path(__file__).resolve().parent
load_dotenv(root / ".env")

TRACE_TOOLS = {
    "ask_owner", "save_specification", "validate_specification", "build_workflow_blocks", "save_workflow_blocks", "validate_workflow_blocks",
}
MAX_VOICE_BYTES = 10 * 1024 * 1024
VOICE_FILE_NAMES = {
    "audio/webm": "voice.webm",
    "audio/mp4": "voice.mp4",
    "audio/wav": "voice.wav",
}


def pipeline_trace(history):
    trace = []
    pending = {}
    turn = 0
    for item in history:
        if item.get("role") == "user":
            turn += 1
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
    force: bool = False


class Session:
    def __init__(self, context: ServiceContext | None = None):
        self.id = uuid4()
        self.context = context
        self.agent = Agent(respond)
        self.lock = Lock()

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
        return {
            "id": self.id,
            "context": self.context,
            "dialog": list(self.agent.dialog),
            "specification": self.agent.specification,
            "revision": self.agent.revision,
            "validation": self.agent.validation,
            "trace": pipeline_trace(self.agent.history),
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


sessions: dict[UUID, Session] = {}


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


@router.post("/beta/sessions")
def create_session(context: ServiceContext | None = None):
    session = Session(context)
    sessions[session.id] = session
    return session.snapshot()


@router.get("/beta/sessions/{session_id}")
def get_session(session_id: UUID):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
    with session.lock:
        return session.snapshot()


@router.post("/beta/sessions/{session_id}/workflows/{workflow_index}/configuration")
async def save_configuration(session_id: UUID, workflow_index: int, request: Request):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
    try:
        data = IntegrationSettings.model_validate(await request.json())
    except ValueError:
        raise HTTPException(422, "Проверьте формат настроек интеграции.") from None
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Копилот ещё обрабатывает сообщение. Попробуйте после ответа.")
    try:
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
            await run_in_threadpool(save_http_credentials, session, owner_cookies(request), origin, credentials)
            configured.update((origin, name) for name in credentials)
        if values:
            agent.workflow_builds = {
                **agent.workflow_builds, key: update_build_settings(build, data.block_id, values),
            }
        if configured:
            session.apply_credential_status(agent.http_credentials | configured)
        return session.snapshot()
    finally:
        session.lock.release()


@router.post("/beta/sessions/{session_id}/publish")
def publish_workflows(session_id: UUID, data: PublishRequest, request: Request):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
    context = session.context
    if context is None:
        raise HTTPException(409, "Создайте диалог с выбранным сервисом.")
    validator_url = os.getenv("WORKFLOW_VALIDATOR_URL", "").strip().rstrip("/")
    if not validator_url:
        raise HTTPException(503, "Адрес валидатора сценариев не настроен.")
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Копилот ещё обрабатывает запрос. Попробуйте позже.")
    try:
        agent = session.agent
        if data.revision != agent.revision or not agent.specification or (not agent.ready and not data.force):
            raise HTTPException(409, "Спецификация обновилась или ещё не проверена.")

        results = []
        with httpx.Client(timeout=15.0, cookies=owner_cookies(request)) as client:
            for workflow in agent.specification.workflows:
                build = agent.workflow_builds.get(workflow.workflow_id)
                result = {"workflowId": workflow.workflow_id, "title": workflow.title}
                if data.force and build and build["summary"]["status"] == "ready":
                    continue
                if not build or not build["blocks"] or (build["summary"]["status"] != "ready" and not data.force):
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
                if build["summary"]["status"] != "ready":
                    result = {**result, "message": "Черновик сохранён принудительно."}
                results.append({**result, "status": "published"})
        return {"results": results}
    finally:
        session.lock.release()


@router.post("/beta/sessions/{session_id}/voice")
async def transcribe_voice(session_id: UUID, request: Request):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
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
        transcript = await run_in_threadpool(transcribe, bytes(audio), filename, content_type)
    except TimewebModerationError:
        raise HTTPException(422, "Timeweb отклонил аудиозапись.") from None
    except RuntimeError as error:
        logger.warning("Voice transcription failed session=%s error=%s", session_id, error)
        raise HTTPException(502, "Не удалось распознать запись. " + str(error)) from None
    return {"text": transcript}


@router.post("/beta/sessions/{session_id}/messages")
def send_message(session_id: UUID, message: Message, request: Request):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Предыдущее сообщение ещё обрабатывается.")
    try:
        agent = session.agent
        history_size, dialog_size = len(agent.history), len(agent.dialog)
        workflow_builds = agent.workflow_builds
        workflow_candidates = agent.workflow_candidates
        specification, validation, revision = agent.specification, agent.validation, agent.revision
        try:
            agent.turn(message.text)
        except RuntimeError as error:
            tools = [
                item.get("name") for item in agent.history[history_size:]
                if item.get("type") == "function_call"
            ]
            logger.warning("Chat turn failed session=%s tools=%s error=%s", session_id, tools, error)
            del agent.history[history_size:]
            del agent.dialog[dialog_size:]
            agent.specification, agent.validation, agent.revision = specification, validation, revision
            agent.workflow_builds = workflow_builds
            agent.workflow_candidates = workflow_candidates
            if isinstance(error, TimewebModerationError):
                raise HTTPException(422, "Timeweb отклонил реплику при проверке модерацией. Переформулируй сообщение и отправь снова.") from error
            raise HTTPException(502, str(error)) from error
        session.refresh_credentials(request)
        return session.snapshot()
    finally:
        session.lock.release()
