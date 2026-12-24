import json
import os
import unittest
from unittest.mock import patch

import httpx

from jsonschema import Draft202012Validator

from agent import Timeweb, Agent, BLOCK_BUILDER_INSTRUCTIONS, Specification, VALIDATION_INSTRUCTIONS
from workflow_blocks import BEHAVIOR_CATALOG, TYPE_SCHEMAS, block_issues, workflow_behavior_blocks
from workflow_checks import block_expression_issues


def specification(trigger="/voice"):
    return {
        "prd": {
            "title": "Озвучка",
            "audience": "Клиент",
            "outcome": "Получить аудио",
            "requirements": [{"id": "r1", "text": "Озвучить текст", "source": "owner"}],
        },
        "workflows": [{
            "title": "Озвучка", "trigger": trigger, "outcome": "Аудио выслано", "requirement_ids": ["r1"],
        }],
    }


def tool(name, **args):
    return [{
        "type": "function_call", "name": name, "call_id": f"call_{name}", "arguments": json.dumps(args),
    }]


def message(text):
    return [{"type": "message", "content": [{"type": "output_text", "text": text}]}]


class Model:
    def __init__(self, *responses):
        self.responses = list(responses)
        self.validations = []
        self.builds = []

    def __call__(self, messages, instructions, **options):
        if instructions == VALIDATION_INSTRUCTIONS:
            self.validations.append(json.loads(messages[0]["content"]))
        if instructions == BLOCK_BUILDER_INSTRUCTIONS:
            self.builds.append(json.loads(messages[0]["content"]))
        response = self.responses.pop(0)
        if isinstance(response, RuntimeError):
            raise response
        return response(messages) if callable(response) else response


def build_and_save(agent, index, source=None):
    result = agent.build_workflow_blocks(index)
    if result.get("status") != "selection_required":
        return result
    if source:
        selected = next(candidate for candidate in result["candidates"] if candidate["source"] == source)
    else:
        selected = result["candidates"][-1]
    return agent.save_workflow_blocks(index, selected["build_id"])


def select_build(messages):
    result = json.loads(messages[-1]["output"])
    candidate = result["candidates"][-1]
    return tool("save_workflow_blocks", workflow_index=0, build_id=candidate["build_id"])


class AgentTest(unittest.TestCase):
    def setUp(self):
        self.enterContext(patch("agent.block_expression_issues", return_value=[]))

    def test_structured_messages_are_parsed_independently_at_each_stage(self):
        graph = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
            {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Ready"}'},
        ], "findings": []}
        model = Model(
            message("I am reviewing the requirements.") + message('{"specification_issues":[],"blocking_questions":[]}'),
            message("I will construct the graph.") + message("The graph has two blocks.") + message(json.dumps(graph)),
            message("I am checking the saved graph.") + message('{"checks":[]}'),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()
        result = agent.build_workflow_blocks(0)
        self.assertEqual(result["status"], "selection_required")
        self.assertEqual(result["build_errors"], [])
        self.assertEqual(agent.workflow_builds, {})
        candidate, = result["candidates"]
        self.assertEqual(candidate["summary"]["block_count"], 2)
        self.assertEqual(candidate["summary"]["block_issues"], [])
        agent.save_workflow_blocks(0, candidate["build_id"])
        self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
        self.assertEqual(len(model.builds), 1)

    def test_invalid_outputs_are_retained_and_cannot_erase_saved_graph(self):
        graph = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
            {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Ready"}'},
        ], "findings": []}
        broken = '{"blocks": ['
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(graph)), message(broken), message("No JSON here"),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()
        build_and_save(agent, 0)
        key = agent.specification.workflows[0].workflow_id
        previous = agent.workflow_builds[key]
        agent.dialog.append({"role": "user", "content": "Finish the graph."})
        result = agent.build_workflow_blocks(0)
        self.assertIs(agent.workflow_builds[key], previous)
        self.assertEqual(model.builds[-1]["previous_blocks"], previous["blocks"])
        self.assertEqual(model.builds[-1]["invalid_output"], [broken])
        self.assertEqual([error["invalid_output"] for error in result["build_errors"]], [[broken], ["No JSON here"]])
        candidate, = result["candidates"]
        self.assertEqual(candidate["source"], "existing")
        self.assertEqual(candidate["build_id"], previous["id"])
        with self.assertRaises(ValueError):
            agent.save_workflow_blocks(0, "unknown")
        agent.save_workflow_blocks(0, candidate["build_id"])
        self.assertEqual(agent.workflow_builds[key]["blocks"], previous["blocks"])
        self.assertEqual(agent.workflow_builds[key]["id"], previous["id"])
        with self.assertRaises(ValueError):
            agent.save_workflow_blocks(0, candidate["build_id"])

    def test_main_agent_can_select_the_initial_or_repaired_graph(self):
        def graph(target):
            return message(json.dumps({"blocks": [
                {"id": "entry", "type": "command", "metadata_json": json.dumps({"command": "/voice", "scope": "entry", "next": target})},
                {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Ready"}'},
            ], "findings": []}))

        for source in ("generated", "repair"):
            with self.subTest(source=source):
                model = Model(message('{"specification_issues":[],"blocking_questions":[]}'), graph("missing"), graph("reply"))
                agent = Agent(model)
                agent.save_specification(Specification.model_validate(specification()))
                agent.validate_specification()
                result = agent.build_workflow_blocks(0)
                self.assertEqual([candidate["source"] for candidate in result["candidates"]], ["generated", "repair"])
                self.assertEqual(agent.workflow_builds, {})
                with self.assertRaises(ValueError):
                    agent.validate_workflow_blocks(0)
                selected = next(candidate for candidate in result["candidates"] if candidate["source"] == source)
                agent.save_workflow_blocks(0, selected["build_id"])
                key = agent.specification.workflows[0].workflow_id
                self.assertEqual(agent.workflow_builds[key]["blocks"], selected["blocks"])
                self.assertEqual(agent.workflow_builds[key]["id"], selected["build_id"])

    def test_workflow_expression_tool_passes_runtime_result_back_to_model(self):
        requests = []
        turns = []
        expression = "dialog.balance > 0"
        variables = {"dialog": {}}
        final = message("{}")

        def evaluator(request):
            requests.append(request)
            self.assertEqual(request.method, "POST")
            self.assertEqual(request.url.path, "/internal/workflow-validator/cel/preview")
            self.assertEqual(json.loads(request.content), [{"expression": expression, "variables": variables}])
            return httpx.Response(200, json=[{"error": "no such key: balance"}])

        def respond(messages, instructions, **options):
            turns.append(list(messages))
            self.assertEqual([item["name"] for item in options["tools"]], ["check_expressions"])
            if len(turns) == 1:
                return tool("check_expressions", cases=[
                    {"label": "first visit", "expression": expression, "variables_json": json.dumps(variables)},
                ])
            return final

        client = httpx.Client(transport=httpx.MockTransport(evaluator))
        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator/"}), patch(
            "workflow_checks.httpx.Client", return_value=client,
        ):
            result = Agent(respond).respond_to_workflow({}, BLOCK_BUILDER_INSTRUCTIONS, {})

        self.assertEqual(result, final)
        self.assertEqual(len(requests), 1)
        result_message = turns[1][-1]
        self.assertEqual(result_message["call_id"], "call_check_expressions")
        self.assertEqual(result_message["type"], "function_call_output")
        self.assertEqual(json.loads(result_message["output"]), {
            "cases": [{
                "label": "first visit", "expression": expression, "variables": variables, "error": "no such key: balance",
            }],
        })

    def test_builder_repairs_a_final_expression_rejected_by_engine(self):
        def candidate(expression):
            return message(json.dumps({"blocks": [
                {"id": "entry", "type": "command",
                 "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                {"id": "reply", "type": "send_message",
                 "metadata_json": json.dumps({"syntaxVersion": 2, "text": "{{" + expression + "}}"})},
            ], "findings": []}))

        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            candidate("input.key.split('/')"), candidate("input.key"),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        checks = []

        def validator(request):
            self.assertEqual(request.url.path, "/internal/workflow-validator/cel/validate-blocks")
            checks.append(json.loads(request.content))
            if len(checks) == 1:
                raise httpx.ReadTimeout("validator timed out", request=request)
            return httpx.Response(200, json=["reply: undeclared reference to split"] if len(checks) == 2 else [])

        client_class = httpx.Client
        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator"}), patch(
            "workflow_checks.httpx.Client",
            side_effect=lambda **_: client_class(transport=httpx.MockTransport(validator)),
        ), patch("agent.block_expression_issues", block_expression_issues):
            agent.validate_specification()
            built = build_and_save(agent, 0)
        self.assertEqual(len(checks), 3)
        self.assertEqual(checks[0], checks[1])
        self.assertEqual(model.builds[-1]["validation_issues"], ["reply: undeclared reference to split"])
        self.assertEqual(built["block_issues"], [])

    def test_outage_rechecks_the_same_graph_when_work_resumes(self):
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps({"blocks": [
                {"id": "entry", "type": "command",
                 "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Ready"}'},
            ], "findings": []})),
            message('{"checks":[]}'),
        )
        agent = Agent(model)
        saved = agent.save_specification(Specification.model_validate(specification()))
        workflow_id = saved["workflows"][0]["workflow_id"]
        requests = []

        def validator(request):
            requests.append(request.content)
            return httpx.Response(503) if len(requests) <= 2 else httpx.Response(200, json=[])

        client_class = httpx.Client
        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": "http://validator"}), patch(
            "workflow_checks.httpx.Client",
            side_effect=lambda **_: client_class(transport=httpx.MockTransport(validator)),
        ), patch("agent.block_expression_issues", block_expression_issues):
            agent.validate_specification()
            pending = build_and_save(agent, 0)
            original = agent.workflow_builds[workflow_id]
            self.assertEqual(pending["status"], "draft")
            self.assertTrue(pending["expression_check_pending"])
            self.assertEqual(pending["block_issues"], [])
            self.assertIsNone(pending["workflow_issues"])
            self.assertEqual(agent.validate_workflow_blocks(0), pending)
            self.assertEqual(agent.workflow_progress()["workflows_to_validate"], [])
            self.assertEqual(agent.workflow_progress()["workflows_without_blocks"], [])
            self.assertEqual(len(requests), 2)

            agent.dialog.append({"role": "user", "content": "Retry the check."})
            self.assertEqual(agent.validate_specification()["workflows_to_validate"], [
                {"workflow_index": 0, "title": original["title"]},
            ])
            self.assertEqual(build_and_save(agent, 0), pending)
            checked = agent.validate_workflow_blocks(0)

        self.assertEqual(checked["status"], "ready")
        self.assertNotIn("expression_check_pending", checked)
        self.assertEqual(agent.workflow_builds[workflow_id]["id"], original["id"])
        self.assertEqual(agent.workflow_builds[workflow_id]["blocks"], original["blocks"])
        self.assertEqual(len(requests), 3)
        self.assertEqual(requests[1:], requests[:1] * 2)
        self.assertEqual(len(model.builds), 1)

    def test_workflow_id_survives_rename_and_reordering(self):
        agent = Agent(Model())
        original = specification()
        original["workflows"].append({**original["workflows"][0], "title": "Support", "trigger": "/support"})
        saved = agent.save_specification(Specification.model_validate(original))
        first, support = (card["workflow_id"] for card in saved["workflows"])
        changed = {**original, "workflows": [
            {**original["workflows"][1], "workflow_id": support},
            {**original["workflows"][0], "title": "Renamed", "trigger": "/new", "workflow_id": first},
            {**original["workflows"][0], "title": "New workflow", "trigger": "/new-workflow", "workflow_id": None},
        ]}
        saved = agent.save_specification(Specification.model_validate(changed))
        ids = [card["workflow_id"] for card in saved["workflows"]]
        self.assertEqual(ids[:2], [support, first])
        self.assertEqual(len(set(ids)), 3)
        changed["workflows"][2]["workflow_id"] = first
        with self.assertRaises(ValueError):
            agent.save_specification(Specification.model_validate(changed))
        changed["workflows"][2]["workflow_id"] = "4cb33c5f-d79b-4858-a433-8e72520e7f2e"
        with self.assertRaises(ValueError):
            agent.save_specification(Specification.model_validate(changed))

    def test_requirement_change_keeps_previous_blocks_until_rebuild_succeeds(self):
        def candidate(text, target="reply"):
            return message(json.dumps({"blocks": [
                {"id": "entry", "type": "command",
                 "metadata_json": json.dumps({"command": "/voice", "scope": "entry", "next": target})},
                {"id": "reply", "type": "send_message", "metadata_json": json.dumps({"text": text})},
            ], "findings": []}))

        clean = message('{"specification_issues":[],"blocking_questions":[]}')
        reviewed = message('{"checks":[]}')
        model = Model(clean, candidate("Old message"), reviewed, clean,
                      candidate("Broken", "missing"), candidate("Still broken", "missing"),
                      candidate("Revised message"), reviewed)
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        workflow_id = agent.specification.workflows[0].workflow_id
        with patch.dict(os.environ, {"WORKFLOW_VALIDATOR_URL": ""}):
            agent.validate_specification()
            build_and_save(agent, 0)
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
            previous = agent.workflow_builds[workflow_id]

            changed = agent.specification.model_dump()
            changed["prd"]["requirements"][0]["text"] = "Read the revised message"
            agent.save_specification(Specification.model_validate(changed))
            self.assertEqual(agent.specification.workflows[0].workflow_id, workflow_id)
            self.assertEqual(agent.workflow_builds[workflow_id]["blocks"], previous["blocks"])
            progress = agent.validate_specification()
            self.assertEqual([card["workflow_index"] for card in progress["workflows_without_blocks"]], [0])
            self.assertEqual(progress["workflows_to_validate"], [])
            with self.assertRaisesRegex(ValueError, "latest requirements"):
                agent.validate_workflow_blocks(0)

            failed = build_and_save(agent, 0, source="existing")
            self.assertEqual(model.builds[1]["previous_blocks"], previous["blocks"])
            self.assertEqual(failed["status"], "draft")
            self.assertTrue(failed["needs_rebuild"])
            self.assertTrue(any("missing" in issue for issue in failed["rebuild_issues"]))
            self.assertEqual(agent.workflow_builds[workflow_id]["id"], previous["id"])
            self.assertEqual(agent.workflow_builds[workflow_id]["blocks"], previous["blocks"])

            updated = build_and_save(agent, 0)
            self.assertEqual(model.builds[-1]["previous_blocks"], previous["blocks"])
            self.assertNotIn("needs_rebuild", updated)
            self.assertEqual(agent.workflow_builds[workflow_id]["blocks"][-1]["metadata"]["text"], "Revised message")
            self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")

    def test_interview_and_revision_after_clarification(self):
        model = Model(
            tool("ask_owner", question="Что должен получить клиент?"),
            tool("save_specification", **specification()),
            tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":["Как клиент запускает озвучку?"]}'),
            tool("ask_owner", question="Как клиент запускает озвучку?"),
            tool("save_specification", **specification("/audio")),
            tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message("Спецификация готова к согласованию."),
        )
        agent = Agent(model)
        self.assertEqual(agent.turn("Хочу бота."), "Что должен получить клиент?")
        self.assertEqual(agent.revision, 0)
        self.assertIsNone(agent.specification)
        self.assertEqual(agent.turn("Клиент отправляет текст и получает аудио."), "Как клиент запускает озвучку?")
        self.assertFalse(agent.ready)
        self.assertEqual(agent.revision, 1)
        self.assertEqual(agent.turn("Командой /audio."), "Спецификация готова к согласованию.")
        self.assertTrue(agent.ready)
        self.assertEqual(agent.revision, 2)
        self.assertEqual(agent.specification.workflows[0].trigger, "/audio")
        self.assertEqual(model.validations[-1]["dialog"][-2]["content"], "Как клиент запускает озвучку?")
        self.assertEqual(model.validations[-1]["dialog"][-1]["content"], "Командой /audio.")
        self.assertFalse(model.responses)

    def test_previous_validation_does_not_approve_new_revision(self):
        clean = message('{"specification_issues":[],"blocking_questions":[]}')
        model = Model(clean, clean)
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        self.assertEqual(agent.validate_specification()["revision"], 1)
        self.assertTrue(agent.ready)
        agent.save_specification(Specification.model_validate(specification("/audio")))
        self.assertFalse(agent.ready)
        self.assertEqual(agent.validate_specification()["revision"], 2)
        self.assertEqual(model.validations[-1]["specification"]["workflows"][0]["trigger"], "/audio")

    def test_model_cannot_supply_a_revision(self):
        agent = Agent(Model(tool("validate_specification", revision=1), message("Invalid arguments.")))
        agent.turn("Validate the specification.")
        result = next(item for item in agent.history if item.get("type") == "function_call_output")
        self.assertEqual(json.loads(result["output"]), {"error": "Arguments do not match the tool schema"})

    def test_unknown_requirement_reaches_model_as_tool_error(self):
        invalid = specification()
        invalid["workflows"][0]["requirement_ids"] = ["missing"]
        model = Model(tool("save_specification", **invalid), tool("ask_owner", question="Уточните требование."))
        agent = Agent(model)
        agent.turn("Опишите сценарий.")
        response = next(item for item in agent.history if item.get("type") == "function_call_output")
        self.assertIn("unknown requirement", json.loads(response["output"])["error"])
        self.assertIsNone(agent.specification)

    def test_validation_can_block_without_asking_the_owner(self):
        model = Model(
            tool("save_specification", **specification()),
            tool("validate_specification"),
            message('{"specification_issues":["The /audio command was lost."],"blocking_questions":[]}'),
            message("The specification needs a correction."),
        )
        agent = Agent(model)
        agent.turn("The entry command is /audio.")
        self.assertFalse(agent.ready)
        result = next(
            item for item in agent.history
            if item.get("type") == "function_call_output" and item.get("call_id") == "call_validate_specification"
        )
        self.assertEqual(json.loads(result["output"])["specification_issues"], ["The /audio command was lost."])


    def test_false_missing_type_is_sent_to_builder_once_with_catalog_and_draft(self):
        fixture = {
            "blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"invoice"}'},
                {"id": "invoice", "type": "create_invoice", "metadata_json": '{"amount":{"value":"700.00","currency":"RUB"}}'},
            ],
            "findings": [{
                "kind": "missing_capability",
                "requirement_id": "r1",
                "message": "Cannot create an invoice.",
                "catalog_block_types": [],
                "missing_block_type": "create_invoice",
                "configuration_fields": [],
            }],
        }
        corrected = {**fixture, "findings": [{
            "kind": "integration_configuration",
            "requirement_id": "r1",
            "message": "Enable payments in the service settings.",
            "catalog_block_types": ["create_invoice"],
            "missing_block_type": None,
            "configuration_fields": [],
        }]}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(fixture)),
            message(json.dumps(corrected)),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()

        draft = build_and_save(agent, 0)
        self.assertEqual(draft["status"], "draft")
        self.assertEqual(draft["block_count"], 2)
        self.assertEqual(draft["findings"], corrected["findings"])
        self.assertEqual(draft["block_issues"], [])
        first, repair = model.builds
        self.assertNotIn("request", first)
        self.assertNotIn("agent_note", first)
        self.assertEqual(first["workflow"]["requirement_ids"], ["r1"])
        self.assertTrue(any("catalog already contains" in issue for issue in repair["validation_issues"]))
        self.assertEqual(len(repair["previous_blocks"]), 2)

    def test_failed_repair_keeps_the_draft_and_allows_three_more_builds_this_turn(self):
        fixture = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"missing"}'},
        ], "findings": []}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            *(
                response
                for _ in range(4)
                for response in (message(json.dumps(fixture)), RuntimeError("Timeweb HTTP 422"))
            ),
            message(json.dumps({"blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Ready"}'},
            ], "findings": []})),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()

        draft = build_and_save(agent, 0)
        self.assertEqual(draft["status"], "draft")
        self.assertEqual(draft["block_count"], 1)
        self.assertTrue(any("unknown block" in issue for issue in draft["block_issues"]))
        self.assertIn("The repair attempt failed: Timeweb HTTP 422", draft["block_issues"])
        for attempt in range(1, 4):
            selection = agent.build_workflow_blocks(0)
            self.assertEqual(selection["status"], "selection_required")
            candidate = next(item for item in selection["candidates"] if item["source"] == "generated")
            draft = agent.save_workflow_blocks(0, candidate["build_id"])
            self.assertEqual(len(model.builds), 2 * (attempt + 1))

        self.assertEqual(build_and_save(agent, 0), draft)
        self.assertEqual(len(model.builds), 8)
        agent.dialog.append({"role": "user", "content": "Try again."})
        updated = build_and_save(agent, 0)
        self.assertEqual(updated["block_issues"], [])
        self.assertEqual(len(model.builds), 9)

    def test_workflow_validation_requires_rechecking_a_repaired_graph(self):
        def graph(price):
            return message(json.dumps({"blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/start","scope":"entry","next":"price"}'},
                {"id": "price", "type": "send_message", "metadata_json": json.dumps({"text": f"{price} RUB"})},
            ], "findings": []}))

        issue = {"requirement_id": "r1", "block_ids": ["price"], "message": "Expected 700 RUB, found 500 RUB."}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            graph(500),
            message(json.dumps({"checks": [{
                **issue, "verdict": "violated", "event": "/start",
                "expected_behavior": "700 RUB", "observed_behavior": "500 RUB",
            }]})),
            graph(700),
            message(json.dumps({"checks": [{
                **issue, "verdict": "satisfied", "event": "/start",
                "expected_behavior": "700 RUB", "observed_behavior": "Show the agreed 700 RUB",
                "message": "The requirement is satisfied.",
            }, {
                **issue, "verdict": "application_owned", "event": "Owner opens the integration form",
                "expected_behavior": "Show a model setting in the form",
                "observed_behavior": "Form fields are outside the graph",
                "message": "The setting is outside graph behavior.",
            }, {
                **issue, "verdict": "violated", "event": "/start",
                "expected_behavior": "700 RUB", "observed_behavior": "700 RUB",
            }]})),
        )
        agent = Agent(model)
        spec = specification("/start")
        spec["prd"]["requirements"][0]["text"] = "Show the price of 700 RUB on /start."
        agent.save_specification(Specification.model_validate(spec))
        agent.validate_specification()

        draft = build_and_save(agent, 0)
        self.assertEqual(draft["block_issues"], [])
        self.assertIsNone(draft["workflow_issues"])
        rejected = agent.validate_workflow_blocks(0)
        self.assertEqual(rejected["status"], "ready")
        self.assertEqual(rejected["workflow_issues"], [issue])
        self.assertEqual(agent.validate_workflow_blocks(0), rejected)

        repaired = build_and_save(agent, 0)
        self.assertEqual(model.builds[-1]["previous_workflow_issues"], [issue])
        self.assertEqual(repaired["status"], "draft")
        self.assertIsNone(repaired["workflow_issues"])
        final = agent.validate_workflow_blocks(0)
        self.assertEqual(final["status"], "ready")
        self.assertEqual(final["workflow_issues"], [])
        self.assertEqual(model.responses, [])

    def test_api_documentation_finding_does_not_block_ready(self):
        finding = {
            "kind": "api_documentation",
            "requirement_id": "r1",
            "message": "Could not verify external HTTP endpoint in Context7.",
            "catalog_block_types": ["http"],
            "missing_block_type": None,
            "configuration_fields": [],
        }
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps({
                "blocks": [
                    {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"call"}'},
                    {"id": "call", "type": "http", "metadata_json": '{"method":"GET","url":"https://example.org/api","response":{"type":"json"}}'},
                ],
                "findings": [finding],
            })),
            message('{"checks":[]}'),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()
        build_and_save(agent, 0)
        checked = agent.validate_workflow_blocks(0)
        self.assertEqual(checked["status"], "ready")
        self.assertEqual(checked["findings"], [finding])
        self.assertEqual(checked["workflow_issues"], [])

    def test_missing_capability_requirements_are_skipped_by_workflow_validator(self):
        # Case 1: all requirements declared missing_capability -> skip LLM call completely.
        missing_r1 = {
            "kind": "missing_capability",
            "requirement_id": "r1",
            "message": "No cron trigger block.",
            "catalog_block_types": [],
            "missing_block_type": "cron_trigger",
            "configuration_fields": [],
        }
        model_all = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps({
                "blocks": [
                    {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                    {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Unsupported"}'},
                ],
                "findings": [missing_r1],
            })),
        )
        agent_all = Agent(model_all)
        agent_all.save_specification(Specification.model_validate(specification()))
        agent_all.validate_specification()
        build_and_save(agent_all, 0)
        checked_all = agent_all.validate_workflow_blocks(0)
        self.assertEqual(checked_all["status"], "draft")
        self.assertEqual(checked_all["workflow_issues"], [])
        self.assertEqual(model_all.responses, [])

        # Case 2: mixed requirements -> only non-missing requirements sent to LLM, r1 violations ignored.
        spec = specification()
        spec["prd"]["requirements"].append({"id": "r2", "text": "Отправить подтверждение", "source": "owner"})
        spec["workflows"][0]["requirement_ids"] = ["r1", "r2"]
        model_partial = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps({
                "blocks": [
                    {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                    {"id": "reply", "type": "send_message", "metadata_json": '{"text":"OK"}'},
                ],
                "findings": [missing_r1],
            })),
            message(json.dumps({"checks": [
                {
                    "requirement_id": "r1", "block_ids": ["reply"], "verdict": "violated",
                    "event": "/voice", "expected_behavior": "Cron", "observed_behavior": "Placeholder",
                    "message": "Should be filtered out.",
                },
                {
                    "requirement_id": "r2", "block_ids": ["reply"], "verdict": "violated",
                    "event": "/voice", "expected_behavior": "Confirm", "observed_behavior": "OK",
                    "message": "Wrong confirmation text.",
                },
            ]})),
        )
        agent_partial = Agent(model_partial)
        agent_partial.save_specification(Specification.model_validate(spec))
        agent_partial.validate_specification()
        build_and_save(agent_partial, 0)
        with patch.object(agent_partial, "respond", wraps=model_partial) as respond:
            checked_partial = agent_partial.validate_workflow_blocks(0)
        context = json.loads(respond.call_args.args[0][0]["content"])
        self.assertEqual([rule["id"] for rule in context["requirements"]], ["r2"])
        self.assertEqual([issue["requirement_id"] for issue in checked_partial["workflow_issues"]], ["r2"])

    def test_unchanged_specification_stops_a_validation_loop(self):
        same = specification()
        model = Model(
            tool("save_specification", **same),
            tool("validate_specification"),
            message('{"specification_issues":["Correct the workflow outcome."],"blocking_questions":[]}'),
            tool("save_specification", **same),
            tool("validate_specification"),
            message("The specification is saved, with an unresolved workflow outcome."),
            message("The workflow outcome remains unresolved."),
            tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message("The specification now passes validation."),
        )
        agent = Agent(model)
        reply = agent.turn("Build a workflow.")
        self.assertIn("unresolved workflow outcome", reply)
        self.assertEqual(agent.revision, 1)
        self.assertFalse(agent.ready)
        self.assertEqual(len(model.validations), 1)
        agent.turn("What is unresolved?")
        self.assertEqual(agent.validation.specification_issues, ["Correct the workflow outcome."])
        agent.turn("The outcome is confirmed now.")
        self.assertEqual(agent.revision, 1)
        self.assertTrue(agent.ready)
        self.assertEqual(len(model.validations), 2)
        self.assertFalse(model.responses)

    def test_workflow_review_receives_related_graph_and_refreshes_when_it_is_added(self):
        def graph(command, steps):
            blocks = [("entry", "command", {"command": command, "scope": "entry", "next": steps[0][0]}), *steps]
            return message(json.dumps({"blocks": [
                {"id": block_id, "type": kind, "metadata_json": json.dumps(metadata)}
                for block_id, kind, metadata in blocks
            ], "findings": []}))

        clean = message('{"checks":[]}')
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            graph("/more_video", [("read", "condition", {
                "cases": [{"predicate": "gt", "ref": "state.attempts", "value": 0, "next": "reply"}],
                "default": "reply",
            }), ("reply", "send_message", {"text": "Send a new greeting."})]),
            clean,
            graph("/start", [("credit", "set_value", {"ref": "state.attempts", "value": 3})]),
            message(json.dumps({"checks": [{
                "requirement_id": "r1", "block_ids": ["read"], "verdict": "violated", "event": "/more_video",
                "expected_behavior": "Read the paid balance.", "observed_behavior": "Read a key that is populated only in the purchase run.",
                "message": "Purchase writes state.attempts in its run; this graph has no local producer.",
            }]})),
        )
        agent = Agent(model)
        spec = specification("/more_video")
        spec["workflows"].append({**spec["workflows"][0], "title": "Purchase", "trigger": "/start"})
        agent.save_specification(Specification.model_validate(spec))
        agent.validate_specification()
        build_and_save(agent, 0)
        self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
        self.assertEqual(model.builds[-1]["related_workflows"], [])

        call, = tool("build_workflow_blocks", workflow_index=1)
        agent.execute(call)
        result = json.loads(agent.history[-1]["output"])
        self.assertEqual(result["workflows_to_save"], [{"workflow_index": 1, "title": "Purchase"}])
        call, = tool("save_workflow_blocks", workflow_index=1, build_id=result["candidates"][0]["build_id"])
        agent.execute(call)
        result = json.loads(agent.history[-1]["output"])
        self.assertEqual([card["workflow_index"] for card in result["workflows_to_validate"]], [0, 1])
        purchase_build = model.builds[-1]
        self.assertEqual(purchase_build["workflow"]["trigger"], "/start")
        follow_up, = purchase_build["related_workflows"]
        self.assertEqual(follow_up["workflow"]["trigger"], "/more_video")
        self.assertEqual(follow_up["blocks"][1]["metadata"]["cases"][0]["ref"], "state.attempts")
        self.assertEqual(agent.validate_specification()["workflows_to_validate"][0]["workflow_index"], 0)
        with patch.object(agent, "respond", wraps=model) as respond:
            checked = agent.validate_workflow_blocks(0)
        context = json.loads(respond.call_args.args[0][0]["content"])
        self.assertEqual(context["workflow"]["trigger"], "/more_video")
        self.assertEqual([block["id"] for block in context["blocks"]], ["entry", "read", "reply"])
        purchase, = context["related_workflows"]
        self.assertEqual(purchase["workflow"]["trigger"], "/start")
        self.assertTrue(purchase["structure_valid"])
        self.assertEqual(purchase["blocks"][1]["metadata"]["ref"], "state.attempts")
        self.assertIn("set_value", {entry["type"] for entry in context["catalog"]})
        self.assertEqual(checked["workflow_issues"][0]["block_ids"], ["read"])
        self.assertEqual(agent.validate_workflow_blocks(0), checked)
        self.assertFalse(model.responses)

    def test_review_uses_catalogue_description_and_original_block_metadata(self):
        blocks = [
            {"id": "receive", "type": "wait_message", "metadata": {"saveAs": "firstAnswer", "next": "confirm"}},
            {"id": "confirm", "type": "command", "metadata": {"command": "/confirm", "scope": "run"}},
        ]
        self.assertEqual(workflow_behavior_blocks(blocks), blocks)
        descriptions = {entry["type"]: entry["description"] for entry in BEHAVIOR_CATALOG}
        self.assertIn("input.<saveAs>", descriptions["wait_message"])
        self.assertIn("<id>.result.text", descriptions["wait_message"])
        self.assertIn("scope run", descriptions["command"])

    def test_routing_is_read_from_catalogue_for_an_unfamiliar_type(self):
        descriptor = Draft202012Validator({
            "type": "object",
            "x-s1-routing": {"entry": {"field": "mode", "value": "open"}, "targetPaths": ["outcomes.*.to"]},
        })
        blocks = [
            {"id": "entry", "type": "fixture_entry", "metadata": {"mode": "open", "outcomes": [{"to": "done"}]}},
            {"id": "done", "type": "send_message", "metadata": {"text": "Done"}},
        ]
        with patch.dict(TYPE_SCHEMAS, {"fixture_entry": descriptor}):
            self.assertEqual(block_issues(blocks), [])
            blocks[0]["metadata"]["outcomes"][0]["to"] = "missing"
            self.assertIn("entry: transition refers to unknown block 'missing'.", block_issues(blocks))

    def test_run_scoped_wait_is_not_an_entry(self):
        blocks = [
            {"id": "wait", "type": "wait_message", "metadata": {"scope": "run", "next": "done"}},
            {"id": "done", "type": "send_message", "metadata": {"text": "Done"}},
        ]
        self.assertIn("The selected workflow needs exactly one explicit entry block.", block_issues(blocks))
        blocks[0]["metadata"]["scope"] = "entry"
        self.assertEqual(block_issues(blocks), [])

    def test_build_tool_rejects_a_free_form_agent_note(self):
        agent = Agent(Model(
            tool("build_workflow_blocks", workflow_index=0, request="Do not create an invoice."),
            message("Invalid arguments."),
        ))
        agent.turn("Build the workflow.")
        result = next(item for item in agent.history if item.get("type") == "function_call_output")
        self.assertEqual(json.loads(result["output"]), {"error": "Arguments do not match the tool schema"})

    def test_decode_error_preserves_raw_attempted_blocks_for_repair(self):
        broken_graph = {
            "blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"analyze"}'},
                {"id": "analyze", "type": "send_message", "metadata_json": '{"text":"unterminated'},
            ],
            "findings": [],
        }
        repaired_graph = {
            "blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"analyze"}'},
                {"id": "analyze", "type": "send_message", "metadata_json": '{"text":"Fixed"}'},
            ],
            "findings": [],
        }
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(broken_graph)),
            message(json.dumps(repaired_graph)),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()
        saved = build_and_save(agent, 0)
        self.assertEqual(saved["block_issues"], [])
        self.assertEqual(len(model.builds[-1]["raw_attempted_blocks"]), 2)
        self.assertEqual(model.builds[-1]["raw_attempted_blocks"][1]["id"], "analyze")

    def test_turn_nudges_when_graphs_remain_unvalidated_or_need_repair(self):
        graph_bad = message(json.dumps({
            "blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Wrong"}'},
            ],
            "findings": [],
        }))
        graph_good = message(json.dumps({
            "blocks": [
                {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"reply"}'},
                {"id": "reply", "type": "send_message", "metadata_json": '{"text":"Right"}'},
            ],
            "findings": [],
        }))
        model = Model(
            tool("save_specification", **specification()),
            tool("validate_specification"),
            message('{"specification_issues":[],"blocking_questions":[]}'),
            tool("build_workflow_blocks", workflow_index=0),
            select_build,
            message("Premature summary before validation."),
            tool("validate_workflow_blocks", workflow_index=0),
            message(json.dumps({"checks": [{
                "requirement_id": "r1", "block_ids": ["reply"], "verdict": "violated",
                "event": "/voice", "expected_behavior": "Right", "observed_behavior": "Wrong",
                "message": "Wrong reply.",
            }]})),
            message("Premature summary before semantic repair."),
            tool("build_workflow_blocks", workflow_index=0),
            graph_good,
            select_build,
            tool("validate_workflow_blocks", workflow_index=0),
            message('{"checks":[]}'),
            message("All workflows are validated and ready."),
        )
        model.responses.insert(4, graph_bad)
        agent = Agent(model)
        reply = agent.turn("Сделай озвучку по /voice.")
        self.assertEqual(reply, "All workflows are validated and ready.")
        wf_id = agent.specification.workflows[0].workflow_id
        self.assertEqual(agent.workflow_builds[wf_id]["summary"]["workflow_issues"], [])
        self.assertEqual(agent.workflow_builds[wf_id]["blocks"][-1]["metadata"]["text"], "Right")


class ApiDocumentationTest(unittest.TestCase):
    def test_explicit_documentation_url_takes_precedence_over_search_filters(self):
        from api_documentation import ApiResearchRequest, research_api

        url = "https://docs.example.org/operations"
        request = ApiResearchRequest(query="GET operation", library="/old/library", version="v1", url=url)
        response = httpx.Response(200, json={"url": url, "content": "GET /v2/records"},
                                  request=httpx.Request("GET", "https://context7.com/api/v3/fetch"))
        with patch.dict(os.environ, {"CONTEXT7_API_KEY": "test-key"}), patch(
            "api_documentation.httpx.get", return_value=response,
        ) as get:
            result = research_api(request)
        self.assertTrue(get.call_args.args[0].endswith("/fetch"))
        self.assertEqual(get.call_args.kwargs["params"]["url"], url)
        self.assertNotIn("library", get.call_args.kwargs["params"])
        self.assertNotIn("version", get.call_args.kwargs["params"])
        self.assertEqual(result["sources"][0]["excerpt"], "GET /v2/records")


class TimewebConnectionTest(unittest.TestCase):
    def test_connection_errors_allow_at_most_five_attempts(self):
        for recovers in (True, False):
            with self.subTest(recovers=recovers):
                attempts = []

                def handle(request):
                    attempts.append(request.content)
                    if len(attempts) == 5 and recovers:
                        return httpx.Response(200, json={"status": "completed"})
                    error = httpx.ConnectTimeout if len(attempts) % 2 else httpx.ConnectError
                    raise error("test connection failed", request=request)

                with (
                    httpx.Client(base_url="https://timeweb.test/v1/", transport=httpx.MockTransport(handle)) as client,
                    patch("agent.sleep") as wait,
                    self.assertLogs("scenario_builder.timeweb", level="WARNING"),
                ):
                    provider = Timeweb(client, "test-model")
                    if recovers:
                        response, body = provider.post_json("responses", "agent_turn", json={"input": "test"})
                        self.assertEqual(response.status_code, 200)
                        self.assertEqual(body["status"], "completed")
                    else:
                        with self.assertRaisesRegex(RuntimeError, "Timeweb request failed"):
                            provider.post_json("responses", "agent_turn", json={"input": "test"})
                    self.assertEqual(len(attempts), 5)
                    self.assertEqual(len(set(attempts)), 1)
                    self.assertEqual([call.args[0] for call in wait.call_args_list], [0.5, 1, 2, 4])

    def test_read_timeout_does_not_send_the_request_again(self):
        attempts = 0

        def handle(request):
            nonlocal attempts
            attempts += 1
            raise httpx.ReadTimeout("test response timed out", request=request)

        with (
            httpx.Client(base_url="https://timeweb.test/v1/", transport=httpx.MockTransport(handle)) as client,
            patch("agent.sleep") as wait,
            self.assertLogs("scenario_builder.timeweb", level="ERROR"),
        ):
            with self.assertRaisesRegex(RuntimeError, "Timeweb request failed"):
                Timeweb(client, "test-model").post_json("responses", "agent_turn", json={"input": "test"})
            self.assertEqual(attempts, 1)
            wait.assert_not_called()


if __name__ == "__main__":
    unittest.main()
