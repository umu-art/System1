import json
import os
import unittest
from unittest.mock import patch
from uuid import UUID, uuid4

import httpx
from fastapi import FastAPI
from fastapi.testclient import TestClient
from jsonschema import Draft202012Validator

import agent as agent_module
import workflow_blocks
from agent import Specification, Validation
from chat_api import router, sessions
from test_agent import Model, message, select_build, specification, tool


INTEGRATION_TYPE = "test_integration"
INTEGRATION_FIELDS = ("provider", "endpoint", "token")
INTEGRATION_SCHEMA = {
    "type": "object",
    "x-s1-copilot-form-fields": list(INTEGRATION_FIELDS),
    "properties": {
        "input": {"type": "string"},
        "provider": {"type": "string", "minLength": 1},
        "endpoint": {"type": "string", "x-s1-copilot-http-url": True},
        "token": {"type": "string", "minLength": 1, "writeOnly": True},
    },
    "required": ["input", *INTEGRATION_FIELDS],
}


def integration_fixture():
    blocks = [
        ("start", "command", {"command": "/lookup", "scope": "entry", "next": "lookup"}),
        ("lookup", INTEGRATION_TYPE, {
            "input": "fixture input", "provider": "fixture-provider",
            "endpoint": "https://example.org/lookup", "token": "provider-key-must-be-dropped",
        }),
    ]
    return [{
        "id": block_id, "type": block_type, "metadata_json": json.dumps(metadata),
    } for block_id, block_type, metadata in blocks]

class ConfigurationTest(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch("agent.block_expression_issues", return_value=[]))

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
            agent.workflow_builds[workflow.workflow_id] = {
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

    def test_publish_skips_previous_graph_after_requirement_change(self):
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        context = {"serviceId": str(uuid4()), "userId": str(uuid4())}
        session_id = UUID(client.post("/beta/sessions", json=context).json()["id"])
        self.addCleanup(sessions.pop, session_id, None)
        agent = sessions[session_id].agent
        agent.save_specification(Specification.model_validate(specification()))
        workflow_id = agent.specification.workflows[0].workflow_id
        blocks = [{"id": "entry", "type": "command", "metadata": {"command": "/voice", "scope": "entry"}}]
        agent.workflow_builds[workflow_id] = workflow_blocks.review_build({
            "id": str(uuid4()), "title": "Voice", "blocks": blocks, "findings": [], "source_issues": [],
            "configuration": set(), "settings": {}, "workflow_issues": [],
        })
        changed = agent.specification.model_dump()
        changed["prd"]["requirements"][0]["text"] = "New requirement"
        agent.save_specification(Specification.model_validate(changed))
        agent.validation = Validation(specification_issues=[], blocking_questions=[])
        path = f"/beta/sessions/{session_id}"
        snapshot = client.get(path).json()
        self.assertEqual(snapshot["workflow_blocks"], [blocks])
        self.assertTrue(snapshot["workflow_builds"][0]["needs_rebuild"])

        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator"}), patch(
            "chat_api.httpx.Client",
        ) as validator:
            response = client.post(f"{path}/publish", json={"revision": 2})
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual([item["status"] for item in response.json()["results"]], ["skipped"])
        validator.return_value.__enter__.return_value.put.assert_not_called()

    def test_force_publish_requires_explicit_request_and_preserves_draft_status(self):
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        context = {"serviceId": str(uuid4()), "userId": str(uuid4())}
        session_id = UUID(client.post("/beta/sessions", json=context).json()["id"])
        self.addCleanup(sessions.pop, session_id, None)
        agent = sessions[session_id].agent
        spec = specification()
        spec["workflows"].append({**spec["workflows"][0], "title": "Missing graph", "trigger": "/missing"})
        spec["workflows"].append({**spec["workflows"][0], "title": "Ready graph", "trigger": "/ready"})
        agent.save_specification(Specification.model_validate(spec))
        agent.validation = Validation(specification_issues=[], blocking_questions=[])
        workflow_id = agent.specification.workflows[0].workflow_id
        blocks = [
            {"id": "entry", "type": "command", "metadata": {"command": "/voice", "scope": "entry", "next": "reply"}},
            {"id": "reply", "type": "send_message", "metadata": {"text": "Draft"}},
        ]
        build = workflow_blocks.review_build({
            "id": str(uuid4()), "title": "Voice", "blocks": blocks, "findings": [],
            "source_issues": ["An unresolved structural finding."], "configuration": set(), "settings": {},
        })
        agent.workflow_builds[workflow_id] = build
        self.assertEqual(build["summary"]["status"], "draft")
        ready_id = agent.specification.workflows[2].workflow_id
        agent.workflow_builds[ready_id] = workflow_blocks.review_build({
            **build, "id": str(uuid4()), "title": "Ready graph",
            "blocks": [
                {"id": "entry", "type": "command",
                 "metadata": {"command": "/ready", "scope": "entry", "next": "reply"}},
                blocks[1],
            ],
            "source_issues": [], "workflow_issues": [],
        })
        self.assertEqual(agent.workflow_builds[ready_id]["summary"]["status"], "ready")

        requests = []
        actual_client = httpx.Client

        def validator(request):
            requests.append(request)
            return httpx.Response(422 if len(requests) == 2 else 200)

        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator"}), patch(
            "chat_api.httpx.Client", side_effect=lambda **opts: actual_client(
                **opts, transport=httpx.MockTransport(validator),
            ),
        ):
            path = f"/beta/sessions/{session_id}/publish"
            normal = client.post(path, json={"revision": 1})
            self.assertEqual([result["status"] for result in normal.json()["results"]], ["skipped", "skipped", "published"])
            self.assertEqual(len(requests), 1)
            self.assertEqual(requests[0].url.path, f"/api/workflow-validator/workflow/{ready_id}/graph")
            self.assertEqual(client.post(path, json={"revision": 2, "force": True}).status_code, 409)
            rejected = client.post(path, json={"revision": 1, "force": True})
            self.assertEqual([result["status"] for result in rejected.json()["results"]], ["failed", "skipped"])
            saved = client.post(path, json={"revision": 1, "force": True})
            self.assertEqual([result["status"] for result in saved.json()["results"]], ["published", "skipped"])
            self.assertEqual(agent.workflow_builds[workflow_id]["summary"]["status"], "draft")

        self.assertEqual(len(requests), 3)
        for request in requests[1:]:
            self.assertEqual(request.url.path, f"/api/workflow-validator/workflow/{workflow_id}/graph")
            self.assertEqual(request.url.params["userId"], context["userId"])
            body = json.loads(request.content)
            self.assertEqual(body["serviceId"], context["serviceId"])
            self.assertEqual(body["blocks"], [
                {**block, "metadata": json.dumps(block["metadata"], ensure_ascii=False)} for block in blocks
            ])

    def build_integration(self, external=False):
        self.enterContext(patch.dict(workflow_blocks.TYPE_SCHEMAS, {
            INTEGRATION_TYPE: Draft202012Validator(INTEGRATION_SCHEMA),
        }))
        self.enterContext(patch.dict(workflow_blocks.CONFIGURATION_FIELDS, {INTEGRATION_TYPE: INTEGRATION_FIELDS}))
        self.enterContext(patch.dict(workflow_blocks.INTEGRATION_FIELDS, {INTEGRATION_TYPE: set(INTEGRATION_FIELDS)}))
        entry = {"type": INTEGRATION_TYPE, "description": "Look up a value via a configured provider.", "schema": INTEGRATION_SCHEMA}
        self.enterContext(patch.object(agent_module, "CATALOG", [*agent_module.CATALOG, entry]))
        self.enterContext(patch.object(agent_module, "BEHAVIOR_CATALOG", [
            *agent_module.BEHAVIOR_CATALOG, workflow_blocks._behavior_descriptor(entry),
        ]))
        fixture = {
            "blocks": integration_fixture(), "findings": [{
                "kind": "integration_configuration", "requirement_id": "r1",
                "message": "Confirm the lookup settings.", "catalog_block_types": [INTEGRATION_TYPE],
                "missing_block_type": None, "configuration_fields": list(INTEGRATION_FIELDS),
            }],
        }
        if external:
            fixture["findings"].append({
                "kind": "integration_configuration", "requirement_id": "r1",
                "message": "Enable lookup in the provider account.",
                "catalog_block_types": [INTEGRATION_TYPE], "missing_block_type": None,
                "configuration_fields": [],
            })
        model = Model(
            tool("save_specification", **specification("/lookup")), tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":[]}'),
            tool("build_workflow_blocks", workflow_index=0), message(json.dumps(fixture)), select_build,
            tool("validate_workflow_blocks", workflow_index=0), message('{"checks":[]}'),
            message("The draft needs settings."),
        )
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        with patch("chat_api.respond", model):
            session_id = client.post("/beta/sessions").json()["id"]
            base = f"/beta/sessions/{session_id}"
            response = client.post(f"{base}/messages", json={"text": "Build a lookup."})
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual(len(model.builds), 1)
        self.assertFalse(model.responses)
        self.assertNotIn("provider-key-must-be-dropped", response.text)
        state = response.json()
        return client, base, state

    def test_service_settings_are_discovered_from_block_catalog(self):
        client, base, state = self.build_integration()
        agent = sessions[UUID(state["id"])].agent
        workflow = agent.specification.workflows[0]
        build = agent.workflow_builds[workflow.workflow_id]
        build["blocks"].extend([
            {"id": "invoice1", "type": "create_invoice", "metadata": {}},
            {"id": "invoice2", "type": "create_invoice", "metadata": {}},
        ])
        self.assertEqual(state["service_settings"], [])
        self.assertEqual(client.get(base).json()["service_settings"], ["sales"])

    def test_secret_does_not_reach_model_when_chat_continues(self):
        client, base, state = self.build_integration()
        secret = "local-form-secret-marker"
        with patch.dict(os.environ, {"S1_ENV": "local"}):
            result = client.post(f"{base}/workflows/0/configuration", json={
                "build_id": state["workflow_configuration"][0]["id"], "block_id": "lookup",
                "values": {"token": secret},
            })
        self.assertEqual(result.status_code, 200, result.text)
        agent = sessions[UUID(state["id"])].agent
        with patch.object(agent, "respond", return_value=message("No changes.")) as respond:
            reply = client.post(f"{base}/messages", json={"text": "Are the settings ready?"})
        self.assertEqual(reply.status_code, 200, reply.text)
        respond.assert_called_once()
        self.assertNotIn(secret, repr(respond.call_args))
        self.assertNotIn(secret, reply.text)

    def test_http_credential_is_saved_once_for_creation_and_polling(self):
        app = FastAPI()
        app.include_router(router)
        client = TestClient(app)
        context = {"serviceId": str(uuid4()), "userId": str(uuid4())}
        session_id = UUID(client.post("/beta/sessions", json=context).json()["id"])
        self.addCleanup(sessions.pop, session_id, None)
        session = sessions[session_id]
        session.agent.save_specification(Specification.model_validate(specification()))
        workflow = session.agent.specification.workflows[0]
        blocks = [
            {"id": "start", "type": "command", "metadata": {"command": "/go", "scope": "entry", "next": "call"}},
            {"id": "call", "type": "http", "metadata": {
                "method": "POST", "url": "https://example.org/speech",
                "headers": {"Authorization": {"$secret": "speech_key", "prefix": "Bearer "}},
                "response": {"type": "json"}, "on": {"success": "status"},
            }},
            {"id": "status", "type": "poll_http", "metadata": {
                "request": {
                    "url": "https://example.org/speech/{id}",
                    "path_params": {"id": {"$cel": "steps.call.result.body.id"}},
                    "headers": {"Authorization": {"$secret": "speech_key", "prefix": "Bearer "}},
                    "response": {"type": "json"},
                },
                "success_when": "response.body.done == true",
            }},
        ]
        build_id = str(uuid4())
        session.agent.workflow_builds[workflow.workflow_id] = workflow_blocks.review_build({
            "id": build_id, "title": workflow.title, "blocks": blocks, "findings": [], "source_issues": [],
            "configuration": {"call", "status"}, "settings": {}, "workflow_issues": [],
        })
        path = f"/beta/sessions/{session_id}/workflows/0/configuration"
        payload = {"build_id": build_id, "block_id": "call", "values": {"credential:speech_key": "private-fixture-key"}}
        self.assertEqual(session.snapshot()["workflow_builds"][0]["configuration_pending"], 2)
        self.assertEqual(client.post(path, json=payload).status_code, 401)
        actual_client = httpx.Client

        def vault(request):
            self.assertEqual(request.method, "PUT")
            self.assertEqual(request.url.path, f"/api/workflow-engine/services/{context['serviceId']}/http-credentials")
            self.assertEqual(request.headers["cookie"], "s1_token=owner-fixture")
            self.assertEqual(json.loads(request.content), {
                "origin": "https://example.org", "values": {"speech_key": "private-fixture-key"},
            })
            return httpx.Response(204)

        with patch.dict(os.environ, {"AUTH_COOKIE_NAME": "s1_token", "WORKFLOW_ENGINE_URL": "http://engine"}), patch(
            "chat_api.httpx.Client", side_effect=lambda **opts: actual_client(**opts, transport=httpx.MockTransport(vault)),
        ):
            client.cookies.set("s1_token", "owner-fixture")
            response = client.post(path, json=payload)

        self.assertEqual(response.status_code, 200, response.text)
        self.assertNotIn("private-fixture-key", response.text)
        data = response.json()
        self.assertEqual(data["workflow_blocks"][0], blocks)
        self.assertEqual(data["workflow_builds"][0]["status"], "ready")
        for section in data["workflow_configuration"][0]["blocks"]:
            self.assertEqual(section["fields"], [{
                "name": "credential:speech_key", "secret": True, "editable": True, "confirmed": True,
                "origin": "https://example.org", "value": None,
            }])
        self.assertEqual(session.agent.workflow_builds[workflow.workflow_id]["settings"], {})

    def test_http_model_is_prefilled_and_can_be_changed_in_the_form(self):
        block = {"id": "call", "type": "http", "metadata": {
            "method": "POST", "url": "https://example.org/speech", "response": {"type": "json"},
            "body": {"type": "json", "value": {"model_id": "selected", "text": "fixture"}},
        }}
        build = {"title": "Speech", "blocks": [block], "findings": [], "source_issues": [],
                 "configuration": {"call"}, "settings": {}}
        form = workflow_blocks.configuration_form(build, True)
        self.assertEqual(form[0]["fields"], [{
            "name": "model", "secret": False, "editable": True, "confirmed": True, "value": "selected",
        }])
        values, errors = workflow_blocks.validate_settings(block, {"model": "updated"}, True)
        self.assertEqual(errors, {})
        updated = workflow_blocks.update_build_settings(build, "call", values)
        self.assertEqual(updated["blocks"][0]["metadata"]["body"]["value"],
                         {"model_id": "updated", "text": "fixture"})
        self.assertEqual(updated["summary"]["configuration_pending"], 0)

    def test_partial_settings_remain_a_draft_until_a_secret_is_saved(self):
        client, base, state = self.build_integration()
        configuration = state["workflow_configuration"][0]
        route = f"{base}/workflows/0/configuration"
        locator = {"build_id": configuration["id"], "block_id": "lookup"}
        self.assertEqual(state["workflow_builds"][0]["configuration_pending"], 1)
        fields = state["workflow_configuration"][0]["blocks"][0]["fields"]
        self.assertEqual({field["name"] for field in fields if field["confirmed"]}, {"provider", "endpoint"})

        invalid = client.post(route, json={**locator, "values": {"endpoint": "invalid"}})
        self.assertEqual(invalid.status_code, 422)
        self.assertIn("endpoint", invalid.json()["detail"]["fields"])
        self.assertNotIn("invalid", invalid.text)

        with patch.dict(os.environ, {"S1_ENV": "local"}):
            partial = client.post(route, json={
                **locator, "values": {"provider": "actual-provider", "endpoint": "https://example.org/lookup"},
            })
            self.assertEqual(partial.status_code, 200, partial.text)
            self.assertEqual(partial.json()["workflow_builds"][0]["configuration_pending"], 1)
            self.assertEqual(partial.json()["workflow_builds"][0]["status"], "draft")

            result = client.post(route, json={**locator, "values": {"token": "private-test-marker"}})
            retrieved = client.get(base)
            self.assertEqual(result.status_code, 200, result.text)
            for response in (result, retrieved):
                self.assertNotIn("private-test-marker", response.text)
                data = response.json()
                secret = next(field for field in data["workflow_configuration"][0]["blocks"][0]["fields"]
                              if field["name"] == "token")
                self.assertTrue(secret["confirmed"])
                self.assertIsNone(secret["value"])
                self.assertEqual(data["workflow_builds"][0]["status"], "ready")
                self.assertEqual(data["workflow_builds"][0]["findings"], [])
                self.assertEqual(data["dialog"], state["dialog"])
                self.assertEqual(data["trace"], state["trace"])

    def test_workflow_validator_input_is_independent_of_form_settings(self):
        client, base, state = self.build_integration()
        agent = sessions[UUID(state["id"])].agent
        key = agent.specification.workflows[0].workflow_id
        calls = []

        def validate(messages, instructions, **options):
            calls.append(messages[0]["content"])
            return message('{"checks":[]}')

        with patch.object(agent, "respond", validate):
            agent.workflow_builds[key]["workflow_issues"] = None
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "draft")
            pending = json.loads(calls[-1])
            self.assertNotIn("integration_configuration", pending)
            self.assertEqual(pending["blocks"][1]["metadata"], {"input": "fixture input"})
            integration_schema = next(entry["schema"] for entry in pending["catalog"] if entry["type"] == INTEGRATION_TYPE)
            self.assertEqual(integration_schema["required"], ["input"])
            self.assertTrue(set(INTEGRATION_FIELDS).isdisjoint(integration_schema["properties"]))
            self.assertNotIn("token", state["workflow_blocks"][0][1]["metadata"])
            with patch.dict(os.environ, {"S1_ENV": "local"}):
                result = client.post(f"{base}/workflows/0/configuration", json={
                    "build_id": state["workflow_configuration"][0]["id"], "block_id": "lookup",
                    "values": {"provider": "test", "endpoint": "https://example.org", "token": "private-fixture-key"},
                })
            self.assertEqual(result.status_code, 200, result.text)
            agent.workflow_builds[key]["workflow_issues"] = None
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
            context = json.loads(calls[-1])
            self.assertEqual(context, pending)
            self.assertNotIn("token", result.json()["workflow_blocks"][0][1]["metadata"])
            self.assertNotIn("private-fixture-key", calls[-1])

    def test_saving_form_does_not_clear_an_external_integration_requirement(self):
        client, base, state = self.build_integration(external=True)
        with patch.dict(os.environ, {"S1_ENV": "local"}):
            response = client.post(f"{base}/workflows/0/configuration", json={
                "build_id": state["workflow_configuration"][0]["id"], "block_id": "lookup",
                "values": {"provider": "test", "endpoint": "https://example.org", "token": "test"},
            })
        self.assertEqual(response.status_code, 200, response.text)
        build = response.json()["workflow_builds"][0]
        self.assertEqual(build["configuration_pending"], 0)
        self.assertEqual(build["status"], "draft")
        self.assertEqual([finding["message"] for finding in build["findings"]],
                         ["Enable lookup in the provider account."])

    def test_reject_stale_forms_and_secret_input_on_stage(self):
        client, base, state = self.build_integration()
        route = f"{base}/workflows/0/configuration"
        build_id = state["workflow_configuration"][0]["id"]
        with patch.dict(os.environ, {"S1_ENV": "stage"}):
            response = client.post(route, json={
                "build_id": build_id, "block_id": "lookup", "values": {"token": "stage-secret-marker"},
            })
            self.assertEqual(response.status_code, 422)
            self.assertNotIn("stage-secret-marker", response.text)
            self.assertIn("token", response.json()["detail"]["fields"])
        stale = client.post(route, json={
            "build_id": "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "block_id": "lookup",
            "values": {"provider": "other-provider"},
        })
        self.assertEqual(stale.status_code, 409)
        self.assertEqual(client.get(base).json()["workflow_builds"][0]["configuration_pending"], 1)
