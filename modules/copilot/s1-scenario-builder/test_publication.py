import json
import unittest
from unittest.mock import patch
from uuid import uuid4

import httpx

from agent import Specification, Validation
from beta import sessions
from main import app
from test_agent import Model, message, specification, tool


class PublicationTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.api = httpx.AsyncClient(transport=httpx.ASGITransport(app=app), base_url="http://builder")
        self.addAsyncCleanup(self.api.aclose)
        self.owner = str(uuid4())
        self.service = str(uuid4())
        created = await self.api.post("/beta/sessions", params={"userId": self.owner})
        self.assertEqual(created.status_code, 200)
        session_id = created.json()["id"]
        self.session = next(s for s in sessions.values() if str(s.id) == session_id)
        self.addCleanup(sessions.pop, self.session.id)
        self.session.agent.save_specification(Specification.model_validate(specification()))
        self.session.agent.validation = Validation(specification_issues=[], blocking_questions=[])
        self.url = f"/internal/scenario-builder/sessions/{session_id}/workflows/0/publish"

    async def publish(self, owner=None, revision=1):
        return await self.api.post(
            self.url, params={"userId": owner or self.owner}, json={"serviceId": self.service, "revision": revision},
        )

    async def test_publish_retries_same_graph_after_timeout(self):
        manifest = {"blockTypes": [{"type": "wait_message", "description": "Wait", "schema": {"type": "object"}}]}
        block = {"id": "start", "type": "wait_message", "metadata": {"scope": "entry", "saveAs": "name"}}
        graph = {"entryBlockId": "start", "blocks": [block]}
        prompts, writes = [], []

        def generate(messages, instructions, **options):
            prompts.append(json.loads(messages[0]["content"]))
            return message(json.dumps(graph))

        self.session.agent.respond = generate

        def handle(request):
            self.assertEqual(request.url.params["userId"], self.owner)
            if request.method == "GET":
                self.assertEqual(request.url.path, "/v1/workflow/manifest")
                return httpx.Response(200, json=manifest)
            self.assertEqual(request.method, "PUT")
            path = request.url.path
            workflow_id = path.split("/")[3]
            self.assertEqual(path, f"/v1/workflow/{workflow_id}/graph")
            writes.append((path, json.loads(request.content)))
            if len(writes) == 1:
                raise httpx.ReadTimeout("Lost response", request=request)
            return httpx.Response(200, json={"serviceId": self.service, "workflowId": workflow_id})

        def client(owner):
            return httpx.Client(
                transport=httpx.MockTransport(handle), base_url="http://validator", params={"userId": str(owner)},
            )

        with patch("publication.validator_client", client):
            self.assertEqual((await self.publish()).status_code, 502)
            response = await self.publish()
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["entryBlockId"], "start")
        self.assertEqual(response.json()["revision"], 1)
        self.assertEqual(writes, [(f"/v1/workflow/{response.json()['workflowId']}/graph", {
            "serviceId": self.service, "blocks": [block],
        })] * 2)
        self.assertEqual(len(prompts), 1)
        self.assertEqual(prompts[0]["manifest"], manifest)
        self.assertEqual(prompts[0]["workflow"]["trigger"], "/voice")

    async def test_new_revision_follows_entry_after_reordering(self):
        def generate(messages, instructions, **options):
            workflow = json.loads(messages[0]["content"])["workflow"]
            return message(json.dumps({"entryBlockId": "start", "blocks": [
                {"id": "start", "type": "command", "metadata": {"scope": "entry", "command": workflow["trigger"]}},
            ]}))

        def handle(request):
            if request.method == "GET":
                return httpx.Response(200, json={"blockTypes": [{"type": "command", "schema": {"type": "object"}}]})
            return httpx.Response(200, json={
                "workflowId": request.url.path.split("/")[3], "serviceId": self.service,
            })

        def client(owner):
            return httpx.Client(transport=httpx.MockTransport(handle), base_url="http://validator")

        self.session.agent.respond = generate
        with patch("publication.validator_client", client):
            initial = await self.publish()
            self.assertEqual(initial.status_code, 200)
            revised = specification()
            revised["workflows"].insert(0, {**revised["workflows"][0], "title": "Справка", "trigger": "/help"})
            self.session.agent.respond = Model(
                tool("save_specification", **revised), tool("validate_specification"),
                message('{"specification_issues":[],"blocking_questions":[]}'), message("Готово."),
            )
            updated = await self.api.post(
                f"/beta/sessions/{self.session.id}/messages", params={"userId": self.owner}, json={"text": "Добавь справку."},
            )
            self.assertEqual(updated.json()["revision"], 2)
            self.session.agent.respond = generate
            added = await self.publish(revision=2)
            self.assertEqual(added.status_code, 200)
            self.assertNotEqual(added.json()["workflowId"], initial.json()["workflowId"])
            self.url = self.url.replace("/0/publish", "/1/publish")
            original = await self.publish(revision=2)
            self.assertEqual(original.status_code, 200)
            self.assertEqual(original.json()["workflowId"], initial.json()["workflowId"])

    async def test_explicit_workflow_id_respects_validator_ownership(self):
        target = str(uuid4())
        self.session.agent.respond = Model(message(json.dumps({"entryBlockId": "start", "blocks": [
            {"id": "start", "type": "wait_message", "metadata": {"scope": "entry"}},
        ]})))

        def handle(request):
            if request.method == "GET":
                return httpx.Response(200, json={"blockTypes": [{"type": "wait_message", "schema": {"type": "object"}}]})
            self.assertEqual(request.url.params["userId"], self.owner)
            self.assertEqual(request.url.path, f"/v1/workflow/{target}/graph")
            return httpx.Response(404)

        with patch("publication.validator_client", return_value=httpx.Client(
            transport=httpx.MockTransport(handle), base_url="http://validator", params={"userId": self.owner},
        )):
            response = await self.api.post(
                self.url, params={"userId": self.owner}, json={"serviceId": self.service, "workflowId": target, "revision": 1},
            )
        self.assertEqual(response.status_code, 404)

    async def test_unavailable_revision_and_wrong_owner(self):
        with patch("publication.validator_client") as upstream:
            self.assertEqual((await self.publish(owner=str(uuid4()))).status_code, 404)
            self.assertEqual((await self.publish(revision=2)).status_code, 409)
            self.session.agent.validation = None
            self.assertEqual((await self.publish()).status_code, 409)
            upstream.assert_not_called()

    async def test_unsupported_workflow_creates_no_definition(self):
        self.session.agent.respond = Model(message('{"unsupportedReason":"Нужна интеграция с календарём."}'))
        requests = []

        def handle(request):
            requests.append(request.method)
            return httpx.Response(200, json={"blockTypes": [{"type": "wait_message", "schema": {"type": "object"}}]})

        with patch("publication.validator_client", return_value=httpx.Client(
            transport=httpx.MockTransport(handle), base_url="http://validator",
        )):
            response = await self.publish()
        self.assertEqual(response.status_code, 422)
        self.assertIn("календарём", response.json()["detail"])
        self.assertEqual(requests, ["GET"])
