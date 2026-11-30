import json
from pathlib import Path
from threading import Lock
from uuid import UUID, uuid4
from typing import Annotated

from dotenv import load_dotenv
from fastapi import APIRouter, Depends, HTTPException, Request
from fastapi.responses import FileResponse
from pydantic import BaseModel

from agent import Agent, Text, TimewebModerationError, timeweb_session

router = APIRouter()
root = Path(__file__).resolve().parent
load_dotenv(root / ".env")

DEFAULT_OWNER = UUID("00000000-0000-0000-0000-000000000001")

def temporary_owner(request: Request) -> UUID:
    values = request.query_params.getlist("userId")
    if not values:
        return DEFAULT_OWNER
    if len(values) == 1:
        try:
            owner = UUID(values[0])
            if owner.int:
                return owner
        except ValueError:
            pass
    raise HTTPException(400, "userId должен содержать один ненулевой UUID.")


Owner = Annotated[UUID, Depends(temporary_owner)]

TRACE_TOOLS = {"ask_owner", "save_specification", "validate_specification"}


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


class Session:
    def __init__(self, owner_id):
        self.id = uuid4()
        self.owner_id = owner_id
        self.graphs = {}
        self.workflow_ids = {}
        self.agent = Agent(respond)
        self.lock = Lock()

    def snapshot(self):
        return {
            "id": self.id,
            "dialog": list(self.agent.dialog),
            "specification": self.agent.specification,
            "revision": self.agent.revision,
            "validation": self.agent.validation,
            "trace": pipeline_trace(self.agent.history),
        }


sessions: dict[UUID, Session] = {}


def respond(*args, **kwargs):
    with timeweb_session() as provider:
        return provider.respond(*args, **kwargs)


class Message(BaseModel):
    text: Text


@router.get("/")
def home():
    return FileResponse(root / "beta.html")


@router.post("/beta/sessions")
def create_session(owner: Owner):
    session = Session(owner)
    sessions[session.id] = session
    return session.snapshot()


def owned_session(session_id: UUID, owner: UUID) -> Session:
    session = sessions.get(session_id)
    if session is None or session.owner_id != owner:
        raise HTTPException(404, "Диалог не найден.")
    return session


@router.get("/beta/sessions/{session_id}")
def get_session(session_id: UUID, owner: Owner):
    session = owned_session(session_id, owner)
    with session.lock:
        return session.snapshot()


@router.post("/beta/sessions/{session_id}/messages")
def send_message(session_id: UUID, message: Message, owner: Owner):
    session = owned_session(session_id, owner)
    if not session.lock.acquire(blocking=False):
        raise HTTPException(409, "Предыдущее сообщение ещё обрабатывается.")
    try:
        agent = session.agent
        history_size, dialog_size = len(agent.history), len(agent.dialog)
        specification, validation, revision = agent.specification, agent.validation, agent.revision
        try:
            agent.turn(message.text)
        except RuntimeError as error:
            del agent.history[history_size:]
            del agent.dialog[dialog_size:]
            agent.specification, agent.validation, agent.revision = specification, validation, revision
            if isinstance(error, TimewebModerationError):
                raise HTTPException(422, "Timeweb отклонил реплику при проверке модерацией. Переформулируй сообщение и отправь снова.") from error
            raise HTTPException(502, str(error)) from error
        if agent.revision != revision:
            session.graphs.clear()
        return session.snapshot()
    finally:
        session.lock.release()
