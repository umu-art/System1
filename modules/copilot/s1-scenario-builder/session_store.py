import base64
import hashlib
import logging
import os
import secrets
from contextlib import contextmanager, nullcontext
from uuid import UUID, uuid4

import jwt
import psycopg
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from fastapi import HTTPException
from psycopg.rows import dict_row
from psycopg.types.json import Jsonb
from psycopg_pool import ConnectionPool
from pydantic import SecretStr

from agent import Specification, TimewebOutput, Validation, sanitize_responses_input
from workflow_blocks import review_build

logger = logging.getLogger("scenario_builder.sessions")
GUEST_COOKIE = "s1_copilot_guest"
SNAPSHOT_VERSION = 1
BUSY = "Предыдущий запрос ещё обрабатывается."


def session_pool():
    url = os.getenv("DATABASE_URL", "").strip()
    if not url:
        return nullcontext(None)
    return ConnectionPool(
        url, open=False, name="copilot-sessions",
        min_size=1, max_size=int(os.getenv("DB_POOL_MAX_SIZE", "8")), timeout=5,
        kwargs={"connect_timeout": 5, "row_factory": dict_row},
        check=ConnectionPool.check_connection,
    )


def parse_public_key(value):
    try:
        return Ed25519PublicKey.from_public_bytes(base64.b64decode(value, validate=True))
    except ValueError as exc:
        raise ValueError("JWT_PUBLIC_KEY must be a base64-encoded 32-byte Ed25519 public key") from exc


def authenticated_owner(request):
    token = request.cookies.get(os.getenv("AUTH_COOKIE_NAME", "s1_token"))
    if not token:
        return None
    try:
        claims = jwt.decode(token, request.app.state.jwt_public_key, algorithms=["EdDSA"],
                            options={"require": ["exp", "sub"]})
        return UUID(claims["sub"])
    except (jwt.InvalidTokenError, TypeError, ValueError):
        raise HTTPException(401, "Войдите в аккаунт заново.") from None


def guest_hash(token):
    return hashlib.sha256(token.encode()).hexdigest() if token else None


def check_owner(db, owner, service_id):
    if service_id and not owner:
        raise HTTPException(401, "Войдите как владелец сервиса.")
    if owner and not db.execute("""
        select 1 from owners.owners where id = %s and not removed
    """, (owner,)).fetchone():
        raise HTTPException(401, "Войдите в аккаунт заново.")
    if service_id and not db.execute("""
        select 1 from owners.services where id = %s and owner_id = %s and not removed
    """, (service_id, owner)).fetchone():
        raise HTTPException(404, "Сервис не найден.")


def authorized_session(db, request, session_id):
    owner = authenticated_owner(request)
    row = db.execute("""
        select s.id, s.service_id, a.id as owner_id
        from scenario_builder.sessions s
        left join owners.services v on v.id = s.service_id and not v.removed
        left join owners.owners a on a.id = coalesce(s.owner_id, v.owner_id) and not a.removed
        where s.id = %s and (a.id = %s or s.guest_token_hash = %s)
    """, (session_id, owner, guest_hash(request.cookies.get(GUEST_COOKIE)))).fetchone()
    if not row:
        raise HTTPException(404, "Диалог не найден.")
    return row


def dump_build(build):
    settings = {
        key: {name: value for name, value in fields.items() if not isinstance(value, SecretStr)}
        for key, fields in build["settings"].items()
    }
    data = {k: v for k, v in build.items() if k not in ("http_credentials", "summary")}
    return {**data, "configuration": sorted(build["configuration"]), "settings": settings}


def load_build(build):
    return review_build({**build, "configuration": set(build["configuration"])})


def map_candidates(candidates, convert):
    return {
        key: {**group, "options": [[source, convert(build)] for source, build in group["options"]]}
        for key, group in candidates.items()
    }


def project(agent):
    return {
        "revision": agent.revision,
        "specification": agent.specification.model_dump(mode="json") if agent.specification else None,
        "validation": agent.validation.model_dump(mode="json") if agent.validation else None,
        "workflow_builds": {key: dump_build(build) for key, build in agent.workflow_builds.items()},
        "workflow_candidates": map_candidates(agent.workflow_candidates, dump_build),
    }


def restore_project(db, session_id, agent):
    row = db.execute("""
        select p.* from scenario_builder.operations o
        join scenario_builder.snapshots p on p.operation_id = o.id
        where o.session_id = %s and o.completed_at is not null and o.error_code is null
        order by o.created desc, o.id desc limit 1
    """, (session_id,)).fetchone()
    if not row:
        return
    if row["format_version"] != SNAPSHOT_VERSION:
        raise HTTPException(409, "Версия сохранённого проекта не поддерживается.")
    agent.revision = row["revision"]
    if row["specification"] is not None:
        agent.specification = Specification.model_validate(row["specification"])
    if row["validation"] is not None:
        agent.validation = Validation.model_validate(row["validation"])
    agent.workflow_builds = {key: load_build(build) for key, build in row["workflow_builds"].items()}
    agent.workflow_candidates = map_candidates(row["workflow_candidates"], load_build)


def save_project(db, operation_id, state):
    db.execute("""
        insert into scenario_builder.snapshots
            (operation_id, format_version, revision, specification, validation, workflow_builds, workflow_candidates)
        values (%s, %s, %s, %s, %s, %s, %s)
    """, (operation_id, SNAPSHOT_VERSION, state["revision"],
          Jsonb(state["specification"]) if state["specification"] else None,
          Jsonb(state["validation"]) if state["validation"] else None,
          Jsonb(state["workflow_builds"]), Jsonb(state["workflow_candidates"])))


def restore_dialog(db, session):
    events = {}
    for event in db.execute("""
        select e.operation_id, e.kind, e.payload from scenario_builder.operations o
        join scenario_builder.events e on e.operation_id = o.id
        where o.session_id = %s and o.completed_at is not null and o.error_code is null
        order by e.created, e.id
    """, (session.id,)):
        events.setdefault(event["operation_id"], []).append(event)

    agent = session.agent
    for row in db.execute("""
        select o.id, o.completed_at, m.role, m.text,
               case when o.completed_at is null and o.locked_until <= now()
                    then 'interrupted' else o.error_code end as error_code
        from scenario_builder.operations o join scenario_builder.messages m on m.operation_id = o.id
        where o.session_id = %s
        order by o.created, o.id, m.created, m.id
    """, (session.id,)):
        message = {"role": row["role"], "content": row["text"]}
        if row["error_code"] or not row["completed_at"]:
            # The owner sees unsuccessful turns, but they never enter the model context.
            message["error_code"] = row["error_code"] or "pending"
            session.incomplete_messages.append((len(agent.dialog), message))
            continue
        agent.dialog.append(message)
        if row["role"] != "user":
            continue
        agent.history.append(message)
        turn = events.get(row["id"], [])
        results = {e["payload"]["call_id"]: e["payload"] for e in turn if e["kind"] == "tool_result"}
        for event in turn:
            item = event["payload"]
            if event["kind"] == "tool_call":
                agent.history.append(item)
                if item["call_id"] in results:
                    agent.history.append(results[item["call_id"]])
            elif event["kind"] == "assistant":
                agent.history.append(item)


def model_usage(output):
    if not isinstance(output, TimewebOutput):
        return None
    response = output.response.json()
    usage = response.get("usage") or {}
    if not isinstance(usage, dict):
        return None
    counts = {k: usage[k] for k in ("input_tokens", "output_tokens", "total_tokens")
              if isinstance(usage.get(k), int)}
    return {"operation": output.operation, "model": response.get("model"), **counts}


def save_events(db, operation_id, history, usage):
    if usage:
        db.execute("""
            insert into scenario_builder.events (operation_id, kind, payload, created)
            values (%s, 'model_usage', %s, clock_timestamp())
        """, (operation_id, Jsonb(usage)))
    for item in sanitize_responses_input(history):
        if item.get("type") == "function_call":
            kind = "tool_call"
        elif item.get("type") == "function_call_output":
            kind = "tool_result"
        elif item.get("role") == "assistant":
            kind = "assistant"
        else:
            continue
        db.execute("""
            insert into scenario_builder.events (operation_id, kind, payload, created)
            values (%s, %s, %s, clock_timestamp())
        """, (operation_id, kind, Jsonb(item)))


def touch_session(db, session_id):
    db.execute("update scenario_builder.sessions set updated = clock_timestamp() where id = %s", (session_id,))


def finish(db, operation_id, error=None):
    row = db.execute("""
        update scenario_builder.operations set completed_at = clock_timestamp(), locked_until = null, error_code = %s
        where id = %s and completed_at is null and locked_until > clock_timestamp()
        returning session_id
    """, (error, operation_id)).fetchone()
    if not row:
        raise HTTPException(409, "Время обработки истекло. Откройте диалог ещё раз.")
    touch_session(db, row["session_id"])


def begin(db, session_id, kind, request, text):
    try:
        operation_id = UUID(request.headers["Idempotency-Key"]) if "Idempotency-Key" in request.headers else uuid4()
    except ValueError:
        raise HTTPException(422, "Idempotency-Key должен быть UUID.") from None
    db.execute("""
        update scenario_builder.operations
        set completed_at = clock_timestamp(), locked_until = null, error_code = 'interrupted'
        where session_id = %s and completed_at is null and locked_until <= clock_timestamp()
    """, (session_id,))
    # The unique index on active operations reserves this chat before we read its state.
    inserted = db.execute("""
        insert into scenario_builder.operations (id, session_id, kind, started_at, locked_until)
        values (%s, %s, %s, clock_timestamp(), clock_timestamp() + interval '5 minutes')
        on conflict do nothing returning id
    """, (operation_id, session_id, kind)).fetchone()
    if not inserted:
        prior = db.execute("""
            select o.kind, o.completed_at, o.error_code, m.text
            from scenario_builder.operations o
            left join scenario_builder.messages m on m.operation_id = o.id and m.role = 'user'
            where o.id = %s and o.session_id = %s
        """, (operation_id, session_id)).fetchone()
        if prior and prior["completed_at"]:
            if text is None or prior["kind"] != kind or prior["text"] != text or prior["error_code"]:
                raise HTTPException(409, "Этот идентификатор уже использован. Создайте новый запрос.")
            return None
        raise HTTPException(409, BUSY)
    return operation_id


class SessionStore:
    def __init__(self, factory, pool: ConnectionPool | None):
        self.factory = factory
        self.pool = pool

    @contextmanager
    def transaction(self):
        if self.pool is None:
            raise HTTPException(503, "Не настроено хранилище диалогов.")
        try:
            with self.pool.connection() as db:
                yield db
        except psycopg.Error as exc:
            logger.error("Session storage failed: %s sqlstate=%s", type(exc).__name__, exc.sqlstate)
            raise HTTPException(503, "Хранилище диалогов недоступно.") from None

    def create(self, context, request, response):
        owner = authenticated_owner(request)
        guest = None
        if context and not owner:
            raise HTTPException(401, "Войдите как владелец сервиса.")
        if context and context.userId != owner:
            raise HTTPException(404, "Сервис не найден.")
        if not owner:
            guest = request.cookies.get(GUEST_COOKIE) or secrets.token_urlsafe(32)
            response.set_cookie(GUEST_COOKIE, guest, httponly=True, samesite="lax",
                                secure=request.url.scheme == "https" or os.getenv("S1_ENV", "local") != "local")
        with self.transaction() as db:
            check_owner(db, owner, context.serviceId if context else None)
            session = self.factory(context)
            db.execute("""
                insert into scenario_builder.sessions(id, service_id, owner_id, guest_token_hash)
                values (%s, %s, %s, %s)
            """, (session.id, context.serviceId if context else None, None if context else owner, guest_hash(guest)))
        return session

    def list_sessions(self, request, service_id, page, size):
        owner = authenticated_owner(request)
        history = """
            from scenario_builder.sessions s
            where s.service_id = %s
              and exists (
                  select 1 from scenario_builder.operations o
                  join scenario_builder.messages m on m.operation_id = o.id
                  where o.session_id = s.id and m.role = 'user'
              )
        """
        with self.transaction() as db:
            db.execute("set transaction isolation level repeatable read, read only")
            check_owner(db, owner, service_id)
            total = db.execute("select count(*) as total " + history, (service_id,)).fetchone()["total"]
            if page * size >= total:
                return {"items": [], "page": page, "size": size, "total": total}
            items = db.execute(f"""
                with page as (
                    select s.id, s.created, coalesce(s.updated, s.created) as updated
                    {history}
                    order by updated desc, s.id desc
                    limit %s offset %s
                )
                select p.id, p.created, p.updated, left(coalesce((
                    select nullif(btrim(snap.specification -> 'prd' ->> 'title'), '')
                    from scenario_builder.operations o
                    join scenario_builder.snapshots snap on snap.operation_id = o.id
                    where o.session_id = p.id and o.completed_at is not null and o.error_code is null
                    order by o.created desc, o.id desc limit 1
                ), (
                    select m.text from scenario_builder.operations o
                    join scenario_builder.messages m on m.operation_id = o.id
                    where o.session_id = p.id and m.role = 'user'
                    order by o.created, o.id, m.created, m.id limit 1
                )), 120) as title
                from page p order by p.updated desc, p.id desc
            """, (service_id, size, page * size)).fetchall()
        for item in items:
            item["title"] = " ".join(item["title"].split()) or "Новый диалог"
        return {"items": items, "page": page, "size": size, "total": total}

    def authorize(self, session_id, request):
        with self.transaction() as db:
            authorized_session(db, request, session_id)

    def _load(self, db, row):
        session = self.factory.from_storage(row)
        restore_project(db, session.id, session.agent)
        restore_dialog(db, session)
        return session

    def get(self, session_id, request):
        with self.transaction() as db:
            # Read the graph, messages and tool results from the same committed turn.
            db.execute("set transaction isolation level repeatable read, read only")
            row = authorized_session(db, request, session_id)
            session = self._load(db, row)
        session.refresh_credentials(request)
        return session

    @contextmanager
    def operation(self, session_id, request, kind, text=None):
        with self.transaction() as db:
            row = authorized_session(db, request, session_id)
            op = begin(db, session_id, kind, request, text)
            if op is not None:
                session = self._load(db, row)
                if text is not None:
                    db.execute("""
                        insert into scenario_builder.messages (operation_id, role, text) values (%s, 'user', %s)
                    """, (op, text))
                    if row["service_id"] is not None:
                        touch_session(db, session_id)
        if op is None:
            session = self.get(session_id, request)
            session.replayed = True
            yield session
            return

        agent = session.agent
        history_start = len(agent.history)
        dialog_start = len(agent.dialog)
        before = project(agent)
        respond = agent.respond
        usage = None

        def checkpoint(*args, **kwargs):
            nonlocal history_start, usage
            # Commit progress and release the connection before the next network call.
            with self.transaction() as db:
                if not db.execute("""
                    update scenario_builder.operations set locked_until = clock_timestamp() + interval '5 minutes'
                    where id = %s and completed_at is null and locked_until > clock_timestamp() returning id
                """, (op,)).fetchone():
                    raise HTTPException(409, "Запрос уже закрыт.")
                save_events(db, op, agent.history[history_start:], usage)
            history_start = len(agent.history)
            usage = None
            output = respond(*args, **kwargs)
            usage = model_usage(output)
            return output

        agent.respond = checkpoint
        try:
            session.refresh_credentials(request)
            yield session
            after = project(agent)
            with self.transaction() as db:
                finish(db, op)
                save_events(db, op, agent.history[history_start:], usage)
                for message in agent.dialog[dialog_start:]:
                    if message["role"] == "assistant":
                        db.execute("""
                            insert into scenario_builder.messages (operation_id, role, text)
                            values (%s, 'assistant', %s)
                        """, (op, message["content"]))
                if before != after:
                    save_project(db, op, after)
        except Exception as exc:
            code = f"http_{exc.status_code}" if isinstance(exc, HTTPException) else "processing_failed"
            try:
                with self.transaction() as db:
                    finish(db, op, code)
                    save_events(db, op, agent.history[history_start:], usage)
            except HTTPException:
                logger.warning("Could not close failed operation %s", op)
            raise
