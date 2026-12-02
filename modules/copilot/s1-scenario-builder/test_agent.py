import json
import unittest
from unittest.mock import patch

from jsonschema import Draft202012Validator

from agent import Agent, BLOCK_BUILDER_INSTRUCTIONS, Specification, VALIDATION_INSTRUCTIONS
from workflow_blocks import BEHAVIOR_CATALOG, TYPE_SCHEMAS, block_issues, workflow_behavior_blocks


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
        return response


class AgentTest(unittest.TestCase):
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


    def test_integration_finding_keeps_draft_without_retrying_configuration(self):
        blocks = [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"audio"}'},
            {"id": "audio", "type": "generate_audio", "metadata_json": '{"input":[{"type":"text","value":"fixture"}],"next":"done"}'},
            {"id": "done", "type": "send_message", "metadata_json": '{"media":{"ref":"audio.result"}}'},
        ]
        configured = [blocks[0], {**blocks[1], "metadata_json": json.dumps({
            **json.loads(blocks[1]["metadata_json"]), "model": "tts-fixture",
        })}, blocks[2]]
        finding = {
            "kind": "integration_configuration",
            "requirement_id": "r1",
            "message": "Choose the audio model.",
            "catalog_block_types": ["generate_audio"],
            "missing_block_type": None,
            "configuration_fields": ["model"],
        }
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps({"blocks": blocks, "findings": [finding]})),
            message(json.dumps({"blocks": configured, "findings": []})),
            message('{"checks":[]}'),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()

        draft = agent.build_workflow_blocks(0)
        workflow = agent.specification.workflows[0]
        key = agent.workflow_key(workflow)
        self.assertEqual(draft["status"], "draft")
        self.assertEqual(draft["findings"], [finding])
        self.assertEqual(draft["block_issues"], [])
        self.assertEqual([block["id"] for block in agent.workflow_builds[key]["blocks"]], ["entry", "audio", "done"])
        self.assertEqual(len(agent.validate_specification()["workflows_to_validate"]), 1)
        self.assertEqual(agent.build_workflow_blocks(0), draft)
        self.assertEqual(len(model.builds), 1)

        agent.dialog.append({"role": "user", "content": "Use tts-fixture."})
        self.assertEqual(agent.build_workflow_blocks(0)["status"], "draft")
        self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
        self.assertEqual(agent.validate_specification()["workflows_without_blocks"], [])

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
            "message": "Configure the invoice.",
            "catalog_block_types": ["create_invoice"],
            "missing_block_type": None,
            "configuration_fields": ["shopId", "returnUrl", "secretKey"],
        }]}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(fixture)),
            message(json.dumps(corrected)),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()

        draft = agent.build_workflow_blocks(0)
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

    def test_failed_repair_keeps_the_first_draft_and_does_not_repeat_this_turn(self):
        fixture = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"missing"}'},
        ], "findings": []}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(fixture)),
            RuntimeError("Timeweb HTTP 422"),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()

        draft = agent.build_workflow_blocks(0)
        self.assertEqual(draft["status"], "draft")
        self.assertEqual(draft["block_count"], 1)
        self.assertTrue(any("unknown block" in issue for issue in draft["block_issues"]))
        self.assertIn("The repair attempt failed: Timeweb HTTP 422", draft["block_issues"])
        self.assertEqual(agent.build_workflow_blocks(0), draft)
        self.assertEqual(len(model.builds), 2)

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

        draft = agent.build_workflow_blocks(0)
        self.assertEqual(draft["block_issues"], [])
        self.assertIsNone(draft["workflow_issues"])
        rejected = agent.validate_workflow_blocks(0)
        self.assertEqual(rejected["status"], "draft")
        self.assertEqual(rejected["workflow_issues"], [issue])
        self.assertEqual(agent.validate_workflow_blocks(0), rejected)

        repaired = agent.build_workflow_blocks(0)
        self.assertEqual(model.builds[-1]["previous_workflow_issues"], [issue])
        self.assertEqual(repaired["status"], "draft")
        self.assertIsNone(repaired["workflow_issues"])
        self.assertEqual(agent.validate_workflow_blocks(0)["status"], "ready")
        self.assertEqual(model.responses, [])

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

    def test_empty_integration_field_leaves_graph_available_for_review(self):
        fixture = {"blocks": [
            {"id": "entry", "type": "command", "metadata_json": '{"command":"/voice","scope":"entry","next":"audio"}'},
            {"id": "audio", "type": "generate_audio", "metadata_json": '{"model":"","input":[{"type":"text","value":"hello"}]}'},
        ], "findings": []}
        model = Model(
            message('{"specification_issues":[],"blocking_questions":[]}'),
            message(json.dumps(fixture)),
            message('{"checks":[]}'),
        )
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        agent.validate_specification()
        draft = agent.build_workflow_blocks(0)
        self.assertEqual(draft["block_issues"], [])
        self.assertEqual(draft["configuration_pending"], 1)
        checked = agent.validate_workflow_blocks(0)
        self.assertEqual(checked["workflow_issues"], [])
        self.assertEqual(checked["status"], "draft")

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


if __name__ == "__main__":
    unittest.main()
