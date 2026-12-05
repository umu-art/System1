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
from workflow_blocks import CONFIGURATION_FIELDS, configuration_form, update_build_settings, validate_settings

logger = logging.getLogger("scenario_builder.beta")
router = APIRouter()
root = Path(__file__).resolve().parent
load_dotenv(root / ".env")

TRACE_TOOLS = {
    "ask_owner", "save_specification", "validate_specification", "build_workflow_blocks", "validate_workflow_blocks",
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


class Session:
    def __init__(self, context: ServiceContext | None = None):
        self.id = uuid4()
        self.context = context
        self.agent = Agent(respond, self.published_components)
        self.lock = Lock()

    def published_components(self):
        url = os.getenv("WORKFLOW_VALIDATOR_URL", "").rstrip("/")
        if not self.context or not url:
            return []
        try:
            response = httpx.get(url + "/api/workflow-validator/workflow/block/manifest",
                                 params=self.context.model_dump(mode="json"), timeout=5)
            response.raise_for_status()
            definitions = [json.loads(raw) for raw in response.json().get("components", [])]
        except (httpx.HTTPError, ValueError):
            return []
        # Only offer definitions that are safe to send verbatim to the builder.
        from copy import deepcopy
        from workflow_blocks import sanitize_component
        usable = []
        for definition in definitions:
            clone = deepcopy(definition)
            try:
                sanitize_component({"type": clone["name"], "metadata": {"definition": clone, "on": {}}})
            except (ValueError, KeyError):
                continue
            if definition == clone:
                usable.append(definition)
        return usable

    def snapshot(self):
        builds = [
            self.agent.workflow_builds.get(self.agent.workflow_key(workflow))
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
            "workflow_configuration": [
                {"id": build["id"], "blocks": configuration_form(build, os.getenv("S1_ENV", "local") == "local")} if build else None
                for build in builds
            ],
        }


sessions: dict[UUID, Session] = {}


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
        key = agent.workflow_key(workflows[workflow_index])
        build = agent.workflow_builds.get(key)
        if not build or build["id"] != str(data.build_id):
            raise HTTPException(409, "Черновик обновился. Откройте текущую версию и повторите ввод.")
        if data.block_id not in build["configuration"]:
            raise HTTPException(404, "Настройки этого блока недоступны.")
        block = next(block for block in build["blocks"] if block["id"] == data.block_id)
        if data.values.keys() - set(CONFIGURATION_FIELDS[block["type"]]):
            raise HTTPException(422, "В форме есть неизвестный параметр.")
        values, errors = validate_settings(block["type"], data.values, os.getenv("S1_ENV", "local") == "local")
        if errors:
            raise HTTPException(422, {"message": "Проверьте выделенные поля.", "fields": errors})
        if not values:
            raise HTTPException(422, "Введите хотя бы один параметр.")
        agent.workflow_builds = {
            **agent.workflow_builds, key: update_build_settings(build, data.block_id, values),
        }
        return session.snapshot()
    finally:
        session.lock.release()


@router.post("/beta/sessions/{session_id}/publish")
def publish_workflows(session_id: UUID, data: PublishRequest):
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
        if data.revision != agent.revision or not agent.ready:
            raise HTTPException(409, "Спецификация обновилась или ещё не проверена.")

        results = []
        with httpx.Client(timeout=15.0) as client:
            for workflow in agent.specification.workflows:
                build = agent.workflow_builds.get(agent.workflow_key(workflow))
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
def send_message(session_id: UUID, message: Message):
    session = sessions.get(session_id)
    if session is None:
        raise HTTPException(404, "Диалог не найден.")
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Предыдущее сообщение ещё обрабатывается.")
    try:
        agent = session.agent
        history_size, dialog_size = len(agent.history), len(agent.dialog)
        workflow_builds = agent.workflow_builds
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
            if isinstance(error, TimewebModerationError):
                raise HTTPException(422, "Timeweb отклонил реплику при проверке модерацией. Переформулируй сообщение и отправь снова.") from error
            raise HTTPException(502, str(error)) from error
        return session.snapshot()
    finally:
        session.lock.release()
