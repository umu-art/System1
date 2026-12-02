import json
import os
import unittest
from unittest.mock import patch
from uuid import UUID, uuid4

import httpx
from fastapi import FastAPI
from fastapi.testclient import TestClient

from agent import Specification, Validation
from chat_api import router, sessions
from test_agent import Model, message, specification, tool


def invoice_fixture():
    blocks = [
        ("start", "command", {"command": "/pay", "scope": "entry", "next": "invoice"}),
        ("invoice", "create_invoice", {
            "shopId": "fixture-shop", "amount": {"value": "700.00", "currency": "RUB"},
            "returnUrl": "https://example.org/return", "secretKey": "provider-key-must-be-dropped",
        }),
    ]
    return [{
        "id": block_id, "type": block_type, "metadata_json": json.dumps(metadata),
    } for block_id, block_type, metadata in blocks]


class ConfigurationTest(unittest.TestCase):
    def test_publish_binds_service_and_retries_with_same_workflow_ids(self):
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        context = {"serviceId": str(uuid4()), "userId": str(uuid4())}
        session_response = client.post("/beta/sessions", json=context)
        self.assertEqual(session_response.json()["context"], context)
        session_id = session_response.json()["id"]
        self.addCleanup(sessions.pop, UUID(session_id), None)
        route = f"/beta/sessions/{session_id}/publish"
        agent = sessions[UUID(session_id)].agent
        raw = specification()
        raw["workflows"].append({**raw["workflows"][0], "title": "Support", "trigger": "/support"})
        raw["workflows"].append({**raw["workflows"][0], "title": "Draft", "trigger": "/draft"})
        agent.save_specification(Specification.model_validate(raw))
        agent.validation = Validation(specification_issues=[], blocking_questions=[])
        for workflow in agent.specification.workflows[:2]:
            agent.workflow_builds[agent.workflow_key(workflow)] = {
                "summary": {"status": "ready"}, "settings": {},
                "blocks": [
                    {"id": "start", "type": "command",
                     "metadata": {"command": workflow.trigger, "scope": "entry", "next": "finish"}},
                    {"id": "finish", "type": "send_message", "metadata": {"text": "Done"}},
                ],
            }
        requests = []
        actual_client = httpx.Client

        def validator(request):
            requests.append(request)
            return httpx.Response(422 if len(requests) == 2 else 200,
                                  json={"workflowId": "fixture", "serviceId": context["serviceId"]})

        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator/"}), patch(
            "chat_api.httpx.Client", side_effect=lambda **opts: actual_client(
                **opts, transport=httpx.MockTransport(validator),
            ),
        ):
            self.assertEqual(client.post(route, json={"revision": 9}).status_code, 409)
            first = client.post(route, json={"revision": 1})
            retry = client.post(route, json={"revision": 1})

        self.assertEqual(first.status_code, 200, first.text)
        self.assertEqual(retry.status_code, 200, retry.text)
        self.assertEqual([item["status"] for item in first.json()["results"]], ["published", "failed", "skipped"])
        self.assertEqual([item["status"] for item in retry.json()["results"]], ["published", "published", "skipped"])
        self.assertEqual(len(requests), 4)
        for index, request in enumerate(requests):
            workflow = agent.specification.workflows[index % 2]
            self.assertEqual(request.method, "PUT")
            self.assertEqual(request.url.path, f"/api/workflow-validator/workflow/{workflow.workflow_id}/graph")
            self.assertEqual(request.url.params["userId"], context["userId"])
            body = json.loads(request.content)
            self.assertEqual(body["serviceId"], context["serviceId"])
            self.assertEqual(json.loads(body["blocks"][0]["metadata"]),
                             {"command": workflow.trigger, "scope": "entry", "next": "finish"})

    def build_invoice(self, external=False):
        fixture = {
            "blocks": invoice_fixture(), "findings": [{
                "kind": "integration_configuration", "requirement_id": "r1",
                "message": "Confirm the payment settings.", "catalog_block_types": ["create_invoice"],
                "missing_block_type": None, "configuration_fields": ["shopId", "returnUrl", "secretKey"],
            }],
        }
        if external:
            fixture["findings"].append({
                "kind": "integration_configuration", "requirement_id": "r1",
                "message": "Configure the external receipt provider.",
                "catalog_block_types": ["create_invoice"], "missing_block_type": None,
                "configuration_fields": [],
            })
        model = Model(
            tool("save_specification", **specification("/pay")), tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":[]}'),
            tool("build_workflow_blocks", workflow_index=0), message(json.dumps(fixture)),
            tool("validate_workflow_blocks", workflow_index=0), message('{"checks":[]}'),
            message("The draft needs settings."),
        )
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        with patch("chat_api.respond", model):
            session_id = client.post("/beta/sessions").json()["id"]
            base = f"/beta/sessions/{session_id}"
            response = client.post(f"{base}/messages", json={"text": "Build a test payment."})
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual(len(model.builds), 1)
        self.assertFalse(model.responses)
        self.assertNotIn("provider-key-must-be-dropped", response.text)
        state = response.json()
        return client, base, state

    def test_partial_settings_remain_a_draft_until_a_secret_is_saved(self):
        client, base, state = self.build_invoice()
        configuration = state["workflow_configuration"][0]
        route = f"{base}/workflows/0/configuration"
        locator = {"build_id": configuration["id"], "block_id": "invoice"}
        self.assertEqual(state["workflow_builds"][0]["configuration_pending"], 3)

        invalid = client.post(route, json={**locator, "values": {"returnUrl": "invalid"}})
        self.assertEqual(invalid.status_code, 422)
        self.assertIn("returnUrl", invalid.json()["detail"]["fields"])
        self.assertNotIn("invalid", invalid.text)

        with patch.dict(os.environ, {"S1_ENV": "local"}):
            partial = client.post(route, json={
                **locator, "values": {"shopId": "actual-shop", "returnUrl": "https://example.org/return"},
            })
            self.assertEqual(partial.status_code, 200, partial.text)
            self.assertEqual(partial.json()["workflow_builds"][0]["configuration_pending"], 1)
            self.assertEqual(partial.json()["workflow_builds"][0]["status"], "draft")

            result = client.post(route, json={**locator, "values": {"secretKey": "private-test-marker"}})
            retrieved = client.get(base)
            self.assertEqual(result.status_code, 200, result.text)
            for response in (result, retrieved):
                self.assertNotIn("private-test-marker", response.text)
                data = response.json()
                secret = next(field for field in data["workflow_configuration"][0]["blocks"][0]["fields"]
                              if field["name"] == "secretKey")
                self.assertTrue(secret["confirmed"])
                self.assertIsNone(secret["value"])
                self.assertEqual(data["workflow_builds"][0]["status"], "ready")
                self.assertEqual(data["workflow_builds"][0]["findings"], [])
                self.assertEqual(data["dialog"], state["dialog"])
                self.assertEqual(data["trace"], state["trace"])

    def test_workflow_validator_input_is_independent_of_form_settings(self):
        client, base, state = self.build_invoice()
        agent = sessions[UUID(state["id"])].agent
        key = agent.workflow_key(agent.specification.workflows[0])
        calls = []

        def validate(messages, instructions, **options):
            calls.append(messages[0]["content"])
            return message('{"checks":[]}')

        with patch.object(agent, "respond", validate):
            agent.workflow_builds[key]["workflow_issues"] = None
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "draft")
            pending = json.loads(calls[-1])
            self.assertNotIn("integration_configuration", pending)
            self.assertEqual(pending["blocks"][1]["metadata"], {"amount": {"value": "700.00", "currency": "RUB"}})
            invoice_schema = next(entry["schema"] for entry in pending["catalog"] if entry["type"] == "create_invoice")
            self.assertEqual(invoice_schema["required"], ["amount"])
            self.assertTrue({"shopId", "secretKey", "returnUrl"}.isdisjoint(invoice_schema["properties"]))
            self.assertNotIn("secretKey", state["workflow_blocks"][0][1]["metadata"])
            with patch.dict(os.environ, {"S1_ENV": "local"}):
                result = client.post(f"{base}/workflows/0/configuration", json={
                    "build_id": state["workflow_configuration"][0]["id"], "block_id": "invoice",
                    "values": {"shopId": "test", "returnUrl": "https://example.org", "secretKey": "private-fixture-key"},
                })
            self.assertEqual(result.status_code, 200, result.text)
            agent.workflow_builds[key]["workflow_issues"] = None
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
            context = json.loads(calls[-1])
            self.assertEqual(context, pending)
            self.assertNotIn("secretKey", result.json()["workflow_blocks"][0][1]["metadata"])
            self.assertNotIn("private-fixture-key", calls[-1])

    def test_saving_form_does_not_clear_an_external_integration_requirement(self):
        client, base, state = self.build_invoice(external=True)
        with patch.dict(os.environ, {"S1_ENV": "local"}):
            response = client.post(f"{base}/workflows/0/configuration", json={
                "build_id": state["workflow_configuration"][0]["id"], "block_id": "invoice",
                "values": {"shopId": "test", "returnUrl": "https://example.org", "secretKey": "test"},
            })
        self.assertEqual(response.status_code, 200, response.text)
        build = response.json()["workflow_builds"][0]
        self.assertEqual(build["configuration_pending"], 0)
        self.assertEqual(build["status"], "draft")
        self.assertEqual([finding["message"] for finding in build["findings"]],
                         ["Configure the external receipt provider."])

    def test_reject_stale_forms_and_secret_input_on_stage(self):
        client, base, state = self.build_invoice()
        route = f"{base}/workflows/0/configuration"
        build_id = state["workflow_configuration"][0]["id"]
        with patch.dict(os.environ, {"S1_ENV": "stage"}):
            response = client.post(route, json={
                "build_id": build_id, "block_id": "invoice", "values": {"secretKey": "stage-secret-marker"},
            })
            self.assertEqual(response.status_code, 422)
            self.assertNotIn("stage-secret-marker", response.text)
            self.assertIn("secretKey", response.json()["detail"]["fields"])
        stale = client.post(route, json={
            "build_id": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "block_id": "invoice",
            "values": {"shopId": "other-shop"},
        })
        self.assertEqual(stale.status_code, 409)
        self.assertEqual(client.get(base).json()["workflow_builds"][0]["configuration_pending"], 3)
