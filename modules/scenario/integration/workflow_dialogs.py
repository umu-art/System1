"""Publish a graph over the validator API and exchange messages through real dialogs."""
import json
import os
import time
from urllib.parse import unquote, urlsplit
from uuid import uuid4

import httpx


def expect_state(engine, message_id, owner, status):
    for _ in range(100):
        result = engine.get(f"/v1/workflow/run/by-message/{message_id}", params={"userId": owner})
        if result.status_code != 404:
            state = result.raise_for_status().json()
            assert state["status"] == status, state
            return state
        time.sleep(0.1)
    raise RuntimeError(f"Message {message_id} was not correlated with a run")


def expect_accepted(engine, run_id, owner):
    for _ in range(100):
        run = engine.get(f"/v1/workflow/run/{run_id}", params={"userId": owner}).raise_for_status().json()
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
    def graph_payload():
        return {"serviceId": service, "blocks": [dict(block, metadata=json.dumps(block["metadata"])) for block in blocks]}

    user = {"userId": owner}
    workflow_id = str(uuid4())
    with httpx.Client(base_url=validator_url, params=user) as validator, \
         httpx.Client(base_url=os.environ["TEST_WORKFLOW_ENGINE_URL"]) as engine, \
         httpx.Client(base_url=os.environ["TEST_DIALOGS_URL"]) as dialogs:
        manifest = validator.get("/v1/workflow/block/manifest").raise_for_status().json()
        types = {item["type"]: json.loads(item["schema"]) for item in manifest["blockTypes"]}
        assert "priority" in types["wait_message"]["properties"]
        assert all(block["type"] in types for block in blocks)
        published = validator.put(f"/v1/workflow/{workflow_id}/graph", json=graph_payload())
        assert published.raise_for_status().json()["workflowId"] == workflow_id
        try:
            saved = validator.get(f"/v1/workflow/{workflow_id}/block/list").raise_for_status().json()
            for block in saved["blocks"]:
                block["metadata"] = json.loads(block["metadata"])
            assert sorted(saved["blocks"], key=lambda b: b["id"]) == sorted(blocks, key=lambda b: b["id"])
            assert engine.get("/v1/workflow/run/info").raise_for_status().json()["service"] == "s1-workflow-engine"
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
            validator.put(f"/v1/workflow/{workflow_id}/graph", json=graph_payload()).raise_for_status()
            answer_id = incoming("Саша")
            completed = expect_state(engine, answer_id, owner, "completed")
            assert completed["runId"] == started["runId"] and json.loads(completed["input"])["name"] == "Саша"
            denied = engine.get(f"/v1/workflow/run/by-message/{answer_id}", params={"userId": str(uuid4())})
            assert denied.status_code == 404
            expect_accepted(engine, completed["runId"], owner)
            check_outbound(dialog_id)
            print(f"PASS workflow={workflow_id} run={completed['runId']} dialog={dialog_id} replies=2")
        finally:
            validator.delete("/v1/workflow", params={"workflowId": workflow_id}).raise_for_status()


if __name__ == "__main__":
    main()
