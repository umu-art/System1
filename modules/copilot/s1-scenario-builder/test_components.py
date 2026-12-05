import json
import unittest
from copy import deepcopy
from pathlib import Path

from agent import Agent, ExtractComponent, Specification
from test_agent import Model, message, specification, tool
from components import children, extract
from workflow_blocks import block_issues


class ComponentTests(unittest.TestCase):
    def test_extract_question_and_use_saved_result(self):
        def node(id, kind, **metadata):
            return dict(id=id, type=kind, metadata=metadata)
        source = [
            node("start", "command", command="/ask", scope="entry", next="ask_text"),
            node("ask_text", "send_message", text="Номер?", next="reply"),
            node("reply", "wait_message", next="use"),
            node("use", "send_message", text={"ref": "reply.result.text"}),
        ]
        original = deepcopy(source)
        request = ExtractComponent(workflow_index=0, name="ask", description="Ask a question",
                                   instance_id="order", version=1, block_ids=["ask_text", "reply"],
                                   settings=[dict(name="question", title="Вопрос", block="ask_text", field="/text")])
        grouped = extract(source, request)
        self.assertEqual(source, original)
        self.assertEqual(block_issues(grouped), [])
        entry, call, use = grouped
        self.assertEqual(entry["metadata"]["next"], "order")
        self.assertEqual(call["metadata"]["on"], {"done": "use"})
        self.assertEqual(use["metadata"]["text"], {"ref": "order.result.result_1.text"})
        call["metadata"]["settings"] = {"question": "Другой вопрос"}
        self.assertEqual(children(call)[0]["metadata"]["text"], "Другой вопрос")

    def test_agent_extracts_component_from_saved_build(self):
        blocks = [
            dict(id="start", type="command", metadata={"scope": "entry", "command": "/ask", "next": "prompt"}),
            dict(id="prompt", type="send_message", metadata={"text": "Номер?", "next": "reply"}),
            dict(id="reply", type="wait_message", metadata={"next": "say"}),
            dict(id="say", type="send_message", metadata={"text": {"ref": "reply.result.text"}}),
        ]
        params = dict(workflow_index=0, name="ask", instance_id="ask_order", version=1, description="Вопрос",
                      block_ids=["prompt", "reply"], settings=[dict(name="question", title="Вопрос", block="prompt", field="/text")])
        extract_call = tool("extract_component")
        extract_call[0]["arguments"] = json.dumps(params)
        model = Model(tool("get_workflow_graph", workflow_index=0), extract_call, message("Готово"))
        agent = Agent(model)
        agent.save_specification(Specification.model_validate(specification()))
        key = agent.workflow_key(agent.specification.workflows[0])
        agent.workflow_builds[key] = dict(title="Заказ", blocks=blocks, source_issues=[], settings={}, configuration=set(),
                                          findings=[], workflow_issues=[], summary={"block_issues": []})
        agent.turn("Выдели вопрос и ожидание в ask.")
        saved = agent.workflow_builds[key]
        self.assertEqual([b["type"] for b in saved["blocks"]], ["command", "ask", "send_message"])
        self.assertEqual(saved["summary"]["block_issues"], [])

    def test_nested_example_matches_catalog(self):
        path = Path(__file__).resolve().parents[3] / "docs/workflow/support.component.json"
        blocks = json.loads(path.read_text())
        self.assertEqual(block_issues(blocks), [])
        inner = children(blocks[1])[0]
        self.assertEqual(children(inner)[0]["metadata"]["text"], "Что произошло с заказом?")
        inner["metadata"]["definition"]["blocks"][0]["metadata"]["next"] = "missing"
        self.assertTrue(block_issues([blocks[0], inner]))
