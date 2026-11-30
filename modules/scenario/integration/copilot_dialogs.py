"""Run against isolated, migrated workflow, dialogs, owners and RabbitMQ services."""
import json
import os
import socket
import subprocess
import sys
import time
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from threading import Thread
from urllib.parse import unquote, urlsplit
from uuid import uuid4

import httpx


BUILDER = Path(__file__).resolve().parents[2] / "copilot" / "s1-scenario-builder"


def message(text):
    return {"type": "message", "content": [{"type": "output_text", "text": text}]}


def tool_call(name, arguments):
    return {"type": "function_call", "call_id": str(uuid4()), "name": name,
            "arguments": json.dumps(arguments, ensure_ascii=False)}


def model_response(request, command, blocks):
    if request.get("tools"):
        used = {item.get("name") for item in request["input"] if item.get("type") == "function_call"}
        if "save_specification" not in used:
            specification = {
                "prd": {"title": "Заказ", "audience": "Клиент", "outcome": "Заказ принят",
                        "requirements": [{"id": "r1", "text": f"По {command} спросить имя", "source": "owner"}]},
                "workflows": [{"title": "Заказ", "trigger": command, "outcome": "Готово", "requirement_ids": ["r1"]}],
            }
            return tool_call("save_specification", specification)
        if "validate_specification" not in used:
            return tool_call("validate_specification", {})
        return message("Сценарий согласован.")
    if request["text"]["format"].get("name") == "validation":
        return message(json.dumps({"specification_issues": [], "blocking_questions": []}))
    prompt = json.loads(request["input"][0]["content"])
    types = {item["type"]: item["schema"] for item in prompt["manifest"]["blockTypes"]}
    assert "priority" in types["wait_message"]["properties"]
    assert prompt["workflow"]["trigger"] == command
    return message(json.dumps({"entryBlockId": "order", "blocks": blocks}, ensure_ascii=False))


@contextmanager
def local_builder(validator_url, command, blocks):
    class Provider(BaseHTTPRequestHandler):
        def do_POST(self):
            assert self.path == "/v1/responses"
            data = self.rfile.read(int(self.headers["Content-Length"]))
            output = model_response(json.loads(data), command, blocks)
            body = json.dumps({"status": "completed", "output": [output]}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, fmt, *args):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Provider) as provider:
        thread = Thread(target=provider.serve_forever, daemon=True)
        thread.start()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        url = f"http://127.0.0.1:{port}"
        env = dict(os.environ, S1_ENV="local", PORT=str(port),
                   OPENAI_API_KEY="test", TIMEWEB_BASE_URL=f"http://127.0.0.1:{provider.server_port}/v1",
                   WORKFLOW_VALIDATOR_URL=validator_url)
        process = subprocess.Popen([sys.executable, "main.py"], cwd=BUILDER, env=env)
        try:
            with httpx.Client(base_url=url, timeout=10) as client:
                for _ in range(100):
                    if process.poll() is not None:
                        raise RuntimeError(f"Builder exited with {process.returncode}")
                    try:
                        if client.get("/readyz").is_success:
                            break
                    except httpx.ConnectError:
                        pass
                    time.sleep(0.1)
                else:
                    raise RuntimeError("Builder did not become ready")
                yield client
        finally:
            process.terminate()
            try:
                process.wait(10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
            provider.shutdown()
            thread.join()


def expect_state(engine, message_id, owner, status):
    for _ in range(100):
        result = engine.get(f"/api/workflow/messages/{message_id}/run", params={"userId": owner})
        if result.status_code != 404:
            state = result.raise_for_status().json()
            assert state["status"] == status, state
            return state
        time.sleep(0.1)
    raise RuntimeError(f"Message {message_id} was not correlated with a run")


def expect_accepted(engine, run_id, owner):
    for _ in range(100):
        run = engine.get(f"/api/workflow/runs/{run_id}", params={"userId": owner}).raise_for_status().json()
        messages = run["messages"]
        assert [item["text"] for item in messages] == ["Введите имя", "Готово"], messages
        statuses = [item["dialogsStatus"] for item in messages]
        if statuses == ["accepted", "accepted"]:
            return
        assert set(statuses) <= {"pending", "accepted"}, statuses
        time.sleep(0.1)
    raise RuntimeError(f"Dialogs did not confirm both messages in run {run_id}")


def check_outbound(dialog_id):
    broker = urlsplit(os.environ["TEST_RABBITMQ_URL"])
    auth = (unquote(broker.username), unquote(broker.password))
    replies = []
    with httpx.Client(base_url=os.environ["TEST_RABBITMQ_MANAGEMENT_URL"], auth=auth) as rabbit:
        for _ in range(100):
            batch = rabbit.post("/api/queues/%2F/s1.dialogs.outbound/get", json={
                "count": 10, "ackmode": "ack_requeue_false", "encoding": "auto", "truncate": 10000,
            }).raise_for_status().json()
            for item in batch:
                reply = json.loads(item["payload"])
                assert reply["dialogId"] == dialog_id, "Expected a dedicated RabbitMQ test environment"
                replies.append(reply["text"])
            if len(replies) >= 2:
                break
            time.sleep(0.1)
    assert replies == ["Введите имя", "Готово"], replies


def main():
    owner, service = os.environ["TEST_USER_ID"], os.environ["TEST_SERVICE_ID"]
    validator_url = os.environ["TEST_WORKFLOW_VALIDATOR_URL"]
    command = "/order_" + uuid4().hex[:8]
    blocks = [
        {"id": "order", "type": "command", "metadata": {"command": command, "scope": "entry", "next": "prompt"}},
        {"id": "prompt", "type": "send_message", "metadata": {"text": "Введите имя", "next": "name"}},
        {"id": "name", "type": "wait_message", "metadata": {"saveAs": "name", "next": "done"}},
        {"id": "done", "type": "send_message", "metadata": {"text": "Готово"}},
    ]
    user = {"userId": owner}
    with local_builder(validator_url, command, blocks) as builder:
        session_id = builder.post("/beta/sessions", params=user).raise_for_status().json()["id"]
        session = builder.post(f"/beta/sessions/{session_id}/messages", params=user,
                               json={"text": f"По {command} спроси имя и ответь Готово."}).raise_for_status().json()
        publication = builder.post(f"/internal/scenario-builder/sessions/{session_id}/workflows/0/publish",
                                   params=user, json={"serviceId": service, "revision": session["revision"]})
        published = publication.raise_for_status().json()
        assert published["entryBlockId"] == "order" and published["serviceId"] == service

    workflow_id = published["workflowId"]
    with httpx.Client(base_url=validator_url, params=user) as validator, \
         httpx.Client(base_url=os.environ["TEST_WORKFLOW_ENGINE_URL"]) as engine, \
         httpx.Client(base_url=os.environ["TEST_DIALOGS_URL"]) as dialogs:
        try:
            saved = validator.get(f"/v1/workflow/{workflow_id}/block/list").raise_for_status().json()
            assert sorted(saved["blocks"], key=lambda b: b["id"]) == sorted(blocks, key=lambda b: b["id"])
            assert engine.get("/api/workflow/info").raise_for_status().json()["service"] == "s1-workflow-engine"
            client_id = dialogs.post("/api/dialogs/client", json={"displayName": "Workflow smoke"}).raise_for_status().json()["id"]
            dialog = dialogs.post("/api/dialogs/dialog", json={"serviceId": service, "clientId": client_id, "type": "private"})
            dialog_id = dialog.raise_for_status().json()["id"]

            def incoming(text):
                return dialogs.post("/api/dialogs/message", json={
                    "dialogId": dialog_id, "clientId": client_id, "direction": "inbound",
                    "externalId": str(uuid4()), "text": text,
                }).raise_for_status().json()["id"]

            start_id = incoming(command)
            started = expect_state(engine, start_id, owner, "waiting_message")
            assert started["workflowId"] == workflow_id and started["blockId"] == "name"
            blocks[-1]["metadata"]["text"] = "Новая редакция"
            validator.put(f"/v1/workflow/{workflow_id}/graph", json={"serviceId": service, "blocks": blocks}).raise_for_status()
            answer_id = incoming("Саша")
            completed = expect_state(engine, answer_id, owner, "completed")
            assert completed["runId"] == started["runId"] and completed["input"]["name"] == "Саша"
            denied = engine.get(f"/api/workflow/messages/{answer_id}/run", params={"userId": str(uuid4())})
            assert denied.status_code == 404
            expect_accepted(engine, completed["runId"], owner)
            check_outbound(dialog_id)
            print(f"PASS workflow={workflow_id} run={completed['runId']} dialog={dialog_id} replies=2")
        finally:
            validator.delete("/v1/workflow", params={"workflowId": workflow_id}).raise_for_status()


if __name__ == "__main__":
    main()
