import base64
import json
import os
import time
import unittest
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier, Event
from types import SimpleNamespace
from unittest.mock import patch
from uuid import uuid4

import httpx
import jwt
import psycopg
from anyio import to_thread
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from fastapi import FastAPI, HTTPException
from fastapi.testclient import TestClient

from agent import TimewebOutput
from chat_api import router
from main import app as service_app
from session_store import authenticated_owner
from test_agent import Model, message, select_build, specification, tool


TEST_URL = os.getenv("TEST_DATABASE_URL")
SESSIONS = "/api/scenario-builder/sessions"
PRIVATE_KEY = Ed25519PrivateKey.generate()
PUBLIC_KEY = base64.b64encode(PRIVATE_KEY.public_key().public_bytes_raw()).decode()


def client():
    app = FastAPI()
    app.include_router(router)
    return TestClient(app)


def owner_token(owner, key=PRIVATE_KEY, algorithm="EdDSA", lifetime=300):
    return jwt.encode({"sub": str(owner), "exp": time.time() + lifetime}, key, algorithm=algorithm)


class OwnerTokenTest(unittest.TestCase):
    def authenticate(self, cookies):
        state = SimpleNamespace(jwt_public_key=PRIVATE_KEY.public_key())
        return authenticated_owner(SimpleNamespace(cookies=cookies, app=SimpleNamespace(state=state)))

    def test_valid_token_returns_owner(self):
        owner = uuid4()
        self.assertEqual(self.authenticate({"s1_token": owner_token(owner)}), owner)

    def test_request_without_token_is_guest(self):
        self.assertIsNone(self.authenticate({}))

    def test_invalid_tokens_are_rejected(self):
        for name, token in {
            "old HS256": owner_token(uuid4(), "old-shared-secret-of-32-bytes-min", "HS256"),
            "expired": owner_token(uuid4(), lifetime=-1),
            "another key": owner_token(uuid4(), Ed25519PrivateKey.generate()),
        }.items():
            with self.subTest(name), self.assertRaises(HTTPException) as raised:
                self.authenticate({"s1_token": token})
            self.assertEqual(raised.exception.status_code, 401)

    def test_service_does_not_start_without_valid_public_key(self):
        for value in ("", "not base64", base64.b64encode(b"short").decode()):
            with self.subTest(value), patch.dict(os.environ, {"DATABASE_URL": "", "JWT_PUBLIC_KEY": value}):
                with self.assertRaisesRegex(ValueError, "JWT_PUBLIC_KEY"), TestClient(service_app):
                    pass


class StorageConfigurationTest(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, {"DATABASE_URL": "", "JWT_PUBLIC_KEY": PUBLIC_KEY}))

    def test_old_session_paths_are_not_registered(self):
        with TestClient(service_app) as api:
            for path in ("/beta/sessions", "/api/scenario-builder/beta/sessions"):
                with self.subTest(path=path):
                    self.assertEqual(api.get(path).status_code, 404)
                    self.assertEqual(api.post(path).status_code, 404)

    def test_missing_database_does_not_create_volatile_sessions(self):
        with TestClient(service_app) as api:
            self.assertEqual(api.post(SESSIONS).status_code, 503)


@unittest.skipUnless(TEST_URL, "Set TEST_DATABASE_URL to a migrated disposable PostgreSQL database")
class SessionStoreTest(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch.dict(os.environ, {
            "DATABASE_URL": TEST_URL, "JWT_PUBLIC_KEY": PUBLIC_KEY, "S1_ENV": "local", "AUTH_COOKIE_NAME": "s1_token",
            "DB_POOL_MAX_SIZE": "1", "COPILOT_MAX_PARALLEL_TURNS": "4",
        }))
        self.enterContext(patch("agent.block_expression_issues", return_value=[]))
        self.db = self.enterContext(psycopg.connect(TEST_URL, autocommit=True))
        self.client = self.enterContext(client())

    def create(self, context=None):
        response = self.client.post(SESSIONS, json=context)
        self.assertEqual(response.status_code, 200, response.text)
        self.sid = response.json()["id"]
        self.path = f"{SESSIONS}/{self.sid}"
        self.addCleanup(self.db.execute, "delete from scenario_builder.sessions where id=%s", (self.sid,))

    def send(self, text, key=None):
        return self.client.post(self.path + "/messages", json={"text": text},
                                headers={"Idempotency-Key": str(key)} if key else {})

    def reconnect(self):
        other = self.enterContext(client())
        other.cookies.update(self.client.cookies)
        self.client = other
        return other.get(self.path)

    def test_parallel_turns_release_the_only_connection_and_leave_api_responsive(self):
        self.create()
        first = self.path
        self.create()
        second = self.path
        pool = self.client.app.state.sessions.pool
        other = self.enterContext(client())
        other.cookies.update(self.client.cookies)
        started = Barrier(3, timeout=10)
        release = Event()

        def respond(messages, *args, **kwargs):
            started.wait()
            if not release.wait(10):
                raise TimeoutError("API did not respond while the model was busy")
            return message("Ответ " + messages[-1]["content"])

        async def limit_shared_workers():
            to_thread.current_default_thread_limiter().total_tokens = 1

        self.client.portal.call(limit_shared_workers)
        with patch("chat_api.respond", respond), ThreadPoolExecutor(max_workers=2) as workers:
            replies = [workers.submit(self.client.post, path + "/messages", json={"text": text})
                       for path, text in [(first, "А"), (second, "Б")]]
            try:
                started.wait()
                self.assertEqual(pool.get_stats()["pool_available"], 1)
                self.assertEqual(self.client.get(first).json()["dialog"][0]["error_code"], "pending")
                self.assertEqual(other.post(second + "/messages", json={"text": "Конфликт"}).status_code, 409)
                self.create()
            finally:
                release.set()
            self.assertEqual([r.result().json()["dialog"][-1]["content"] for r in replies], ["Ответ А", "Ответ Б"])
        self.assertEqual(pool.get_stats()["connections_num"], 1)
        self.assertEqual(pool.get_stats()["pool_available"], 1)

    def test_pool_exhaustion_recovers_and_shutdown_closes_pool(self):
        self.create()
        with client() as api:
            api.cookies.update(self.client.cookies)
            pool = api.app.state.sessions.pool
            with pool.connection():
                with patch.object(pool, "timeout", 0.05):
                    self.assertEqual(api.get(self.path).status_code, 503)
            self.assertEqual(api.get(self.path).status_code, 200)
        self.assertTrue(pool.closed)

    def test_read_does_not_require_a_session_write_lock(self):
        self.create()
        with self.db.transaction():
            self.db.execute("select id from scenario_builder.sessions where id=%s for update", (self.sid,))
            self.assertEqual(self.client.get(self.path).json()["dialog"], [])

    def test_history_candidates_and_saved_graph_survive_new_clients(self):
        self.create()
        graph = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
            {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Привет"}'},
        ], "findings": []}
        model = Model(tool("ask_owner", question="Что показать?"),
                      tool("save_specification", **specification()), tool("validate_specification"),
                      message('{"specification_issues":[],"blocking_questions":[]}'),
                      tool("build_workflow_blocks", workflow_index=0), message(json.dumps(graph)),
                      message("Выбрал вариант графа."))
        with patch("chat_api.respond", model):
            first = self.send("Идея для бота").json()
            self.assertEqual(self.reconnect().json(), first)
            candidates = self.send("Приветствие").json()
        self.assertEqual(self.reconnect().json(), candidates)
        self.assertEqual(len(model.validations[0]["dialog"]), 3)
        self.assertEqual(candidates["trace"][0]["tool"], "ask_owner")
        build = candidates["trace"][-1]["result"]["candidates"][0]["build_id"]
        model = Model(tool("save_workflow_blocks", workflow_index=0, build_id=build),
                      tool("validate_workflow_blocks", workflow_index=0), message('{"checks":[]}'),
                      message("Готово"))
        with patch("chat_api.respond", model):
            saved = self.send("Сохрани").json()
        self.assertEqual(saved["workflow_builds"][0]["status"], "ready")
        self.assertEqual(self.reconnect().json(), saved)
        with client() as guest:
            self.assertEqual(guest.get(self.path).status_code, 404)
        with patch("chat_api.respond", side_effect=RuntimeError("provider failed")):
            self.assertEqual(self.send("Сбой").status_code, 502)
        current = self.reconnect().json()
        self.assertEqual(current["dialog"][-1]["error_code"], "http_502")
        self.assertEqual(current["workflow_blocks"], saved["workflow_blocks"])
        history = []

        def resume(messages, *args, **kwargs):
            history.extend(messages)
            return tool("ask_owner", question="Уточнить адрес?")

        with patch("chat_api.respond", side_effect=resume):
            continued = self.send("Продолжай").json()
            self.assertEqual(continued["trace"][-1]["turn"], 5)
            self.assertEqual(continued, self.reconnect().json())
        self.assertNotIn("Сбой", repr(history))
        self.assertEqual(sum(m.get("role") == "user" for m in history), 4)
        self.assertEqual(sum(m.get("name") == "ask_owner" for m in history), 1)
        count = self.db.execute("""
            select count(*) from scenario_builder.snapshots s join scenario_builder.operations o
            on o.id=s.operation_id where o.session_id=%s
        """, (self.sid,)).fetchone()[0]
        self.assertEqual(count, 2)

    def test_before_provider_idempotency_and_expired_operations(self):
        self.create()
        request_id = uuid4()

        def observe(*args, **kwargs):
            self.assertEqual(self.db.execute(
                "select text from scenario_builder.messages where operation_id=%s", (request_id,)
            ).fetchone(), ("Покажи меню",))
            self.assertEqual(self.send("Ещё один запрос").status_code, 409)
            return TimewebOutput(message("Меню"), httpx.Response(200, json={
                "model": "test", "usage": {"input_tokens": 7, "output_tokens": 2, "total_tokens": 9},
                "private": "do-not-store",
            }), "agent_turn")

        with patch("chat_api.respond", side_effect=observe) as provider:
            result = self.send("Покажи меню", request_id)
            self.assertEqual(result.status_code, 200, result.text)
            self.assertEqual(self.send("Покажи меню", request_id).json(), result.json())
            self.assertEqual(self.send("Другой текст", request_id).status_code, 409)
            provider.assert_called_once()
        usage = self.db.execute("""
            select payload from scenario_builder.events where operation_id=%s and kind='model_usage'
        """, (request_id,)).fetchone()[0]
        self.assertEqual(usage, {"operation": "agent_turn", "model": "test", "input_tokens": 7,
                                 "output_tokens": 2, "total_tokens": 9})
        old = self.db.execute("""
            insert into scenario_builder.operations (session_id, kind, created, locked_until)
            values (%s,'message',now()-interval '1 hour',now()-interval '1 second') returning id
        """, (self.sid,)).fetchone()[0]
        self.db.execute("""
            insert into scenario_builder.messages (operation_id, role, text) values (%s, 'user', 'Зависший запрос')
        """, (old,))
        self.assertIn({"role": "user", "content": "Зависший запрос", "error_code": "interrupted"},
                      self.client.get(self.path).json()["dialog"])
        with patch("chat_api.respond", return_value=message("Продолжаю")):
            self.assertEqual(self.send("Продолжай").status_code, 200)
        self.assertEqual(self.db.execute(
            "select error_code from scenario_builder.operations where id=%s", (old,)
        ).fetchone(), ("interrupted",))

    def test_expired_reply_cannot_overwrite_a_new_turn(self):
        self.create()
        request_id = uuid4()

        def late(*args, **kwargs):
            self.db.execute("""
                update scenario_builder.operations
                set created=now()-interval '5 minutes', started_at=now()-interval '4 minutes',
                    locked_until=now()-interval '1 second'
                where id=%s
            """, (request_id,))
            with patch("chat_api.respond", return_value=message("Новый ответ")):
                self.assertEqual(self.send("Новый вопрос").status_code, 200)
            return message("Опоздавший ответ")

        with patch("chat_api.respond", side_effect=late):
            self.assertEqual(self.send("Первый вопрос", request_id).status_code, 409)
        result = self.reconnect().json()
        self.assertEqual(result["dialog"][0]["error_code"], "interrupted")
        self.assertEqual(result["dialog"][-1]["content"], "Новый ответ")
        self.assertNotIn("Опоздавший ответ", str(result))

    def login(self):
        owner = self.db.execute("insert into owners.owners(email) values (%s) returning id",
                                (f"{uuid4()}@example.test",)).fetchone()[0]
        self.addCleanup(self.db.execute, "delete from owners.owners where id=%s", (owner,))
        service = self.db.execute("insert into owners.services(owner_id, name) values (%s,'Session test') returning id",
                                  (owner,)).fetchone()[0]
        context = {"serviceId": str(service), "userId": str(owner)}
        self.client.cookies.set("s1_token", owner_token(owner))
        return context

    def test_service_owner_verified_on_create_and_reopen(self):
        context = self.login()
        with client() as guest:
            self.assertEqual(guest.post(SESSIONS, json=context).status_code, 401)
        self.assertEqual(self.client.post(SESSIONS, json={**context, "userId": str(uuid4())}).status_code, 404)
        self.create(context)
        self.assertEqual(self.reconnect().json()["context"], context)
        with client() as guest:
            self.assertEqual(guest.get(self.path).status_code, 404)
        self.db.execute("update owners.services set removed=true where id=%s", (context["serviceId"],))
        self.assertEqual(self.reconnect().status_code, 404)

    def test_history_is_scoped_to_the_owner_and_selected_service(self):
        context = self.login()
        params = {"serviceId": context["serviceId"]}
        self.create(context)
        first_id = self.sid
        with patch("chat_api.respond", Model(tool("save_specification", **specification()), message("Готово"))):
            self.assertEqual(self.send("Идея").status_code, 200)
        self.create()
        with patch("chat_api.respond", return_value=message("Ответ")):
            self.send("Личный диалог")
        with TestClient(service_app) as api:
            self.assertEqual(api.get(SESSIONS, params=params).status_code, 401)
            api.cookies.update(self.client.cookies)
            self.assertEqual(api.get(SESSIONS).status_code, 422)
            response = api.get(SESSIONS, params=params)
            self.assertEqual(response.status_code, 200, response.text)
            self.assertEqual(response.headers["cache-control"], "no-store")
            items = response.json()["items"]
            self.assertEqual([s["id"] for s in items], [first_id])
            self.assertEqual(items[0]["title"], specification()["prd"]["title"])
            self.assertEqual(set(items[0]), {"id", "title", "created", "updated"})
            other = self.db.execute("insert into owners.services(owner_id,name) values (%s,'Other') returning id",
                                    (context["userId"],)).fetchone()[0]
            self.assertEqual(api.get(SESSIONS, params={"serviceId": str(other)}).json(),
                             {"items": [], "page": 0, "size": 20, "total": 0})
            self.login()
            api.cookies.update(self.client.cookies)
            self.assertEqual(api.get(SESSIONS, params=params).status_code, 404)

    def test_service_history_pagination_and_continuation(self):
        context = self.login()
        params = {"serviceId": context["serviceId"]}
        ids = []
        with patch("chat_api.respond", return_value=message("Ответ")):
            for i in range(22):
                self.create(context)
                ids.append(self.sid)
                self.assertEqual(self.send(f"Запрос\n   {i}").status_code, 200)
        self.create(context)
        self.db.execute("update scenario_builder.sessions set updated=now() where id=any(%s::uuid[])", (ids,))
        with TestClient(service_app) as api:
            api.cookies.update(self.client.cookies)
            page = api.get(SESSIONS, params=params).json()
            self.assertEqual((page["page"], page["size"], page["total"], len(page["items"])), (0, 20, 22, 20))
            tail = api.get(SESSIONS, params={**params, "page": 1}).json()
            self.assertEqual((tail["page"], tail["size"], tail["total"], len(tail["items"])), (1, 20, 22, 2))
            items = page["items"] + tail["items"]
            self.assertEqual([s["id"] for s in items], sorted(ids, reverse=True))
            self.assertEqual(api.get(SESSIONS, params={**params, "page": 2, "size": 3}).json(),
                             {"items": items[6:9], "page": 2, "size": 3, "total": 22})
            self.assertEqual(api.get(SESSIONS, params={**params, "page": 2}).json(),
                             {"items": [], "page": 2, "size": 20, "total": 22})
            for invalid in ({"page": -1}, {"size": 0}, {"size": 101}):
                with self.subTest(invalid=invalid):
                    self.assertEqual(api.get(SESSIONS, params={**params, **invalid}).status_code, 422)
            last_id = items[-1]["id"]
            self.assertEqual(items[-1]["title"], f"Запрос {ids.index(last_id)}")
            self.path = f"{SESSIONS}/{last_id}"
            self.assertEqual(api.get(self.path).status_code, 200)
            self.assertEqual(api.get(SESSIONS, params=params).json(), page)

            def latest():
                return api.get(SESSIONS, params={**params, "size": 1}).json()["items"][0]["id"]

            def respond(*args, **kwargs):
                self.assertEqual(latest(), last_id)
                return message("Продолжаю")

            with patch("chat_api.respond", respond):
                self.assertEqual(len(self.send("Ещё").json()["dialog"]), 4)
            self.assertEqual(latest(), last_id)

    def test_api_key_stays_in_credential_service(self):
        self.create(self.login())
        secret = "fixture-only-" + uuid4().hex
        saved = []

        def vault(request):
            if request.method == "PUT":
                saved.append(json.loads(request.content))
                return httpx.Response(204)
            return httpx.Response(200, json=[{"origin": "https://example.org", "name": "speech_key"}] if saved else [])

        graph = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"call"}'},
            {"id": "call", "type": "http", "metadata_json": json.dumps({
                "method": "GET", "url": "https://example.org/speech",
                "headers": {"Authorization": {"$secret": "speech_key", "prefix": "Bearer "}},
                "response": {"type": "json"},
            })},
        ], "findings": []}
        model = Model(tool("save_specification", **specification()), tool("validate_specification"),
                      message('{"specification_issues":[],"blocking_questions":[]}'),
                      tool("build_workflow_blocks", workflow_index=0), message(json.dumps(graph)), select_build,
                      message("Нужен ключ."))
        real_client = httpx.Client
        with patch("chat_api.httpx.Client", side_effect=lambda **kw: real_client(
                **kw, transport=httpx.MockTransport(vault))):
            with patch("chat_api.respond", model):
                state = self.send("Подключи API").json()
            config = state["workflow_configuration"][0]
            result = self.client.post(self.path + "/workflows/0/configuration", json={
                "build_id": config["id"], "block_id": "call", "values": {"credential:speech_key": secret},
            })
            self.assertEqual(result.status_code, 200, result.text)
            self.assertEqual(len(saved), 1)
            self.assertIn(secret, str(saved))
            self.assertNotIn(secret, result.text)
            self.assertEqual(self.reconnect().json(), result.json())
            with patch("chat_api.respond", return_value=message("Да.")) as provider:
                self.assertEqual(self.send("Готово?").status_code, 200)
            self.assertNotIn(secret, repr(provider.call_args))
        for table in ("snapshots", "events", "messages"):
            rows = self.db.execute(
                f"select to_jsonb(t)::text from scenario_builder.{table} t "
                "join scenario_builder.operations o on o.id=t.operation_id where o.session_id=%s", (self.sid,)
            ).fetchall()
            self.assertTrue(rows)
            self.assertNotIn(secret, repr(rows))
