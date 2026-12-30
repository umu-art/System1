import unittest

from workflow_blocks import BuildResult, GeneratedBlock, block_issues


def _start_block(next_id):
    return {"id": "start", "type": "command", "metadata": {"scope": "entry", "command": "/start", "next": next_id}}


class WorkflowStaticLintTest(unittest.TestCase):
    def test_decode_blocks_repairs_trailing_comma_and_fences(self):
        result = BuildResult(
            blocks=[
                GeneratedBlock(
                    id="msg",
                    type="send_message",
                    metadata_json='```json\n{"text": "Hello",}\n```',
                )
            ],
            findings=[],
        )
        blocks, issues = result.decode_blocks()
        self.assertEqual(issues, [])
        self.assertEqual(blocks[0]["metadata"], {"text": "Hello"})

    def test_rejects_steps_prefix_in_ref_and_unknown_ref_block(self):
        blocks = [
            _start_block("save"),
            {"id": "save", "type": "set_value", "metadata": {"ref": "state.out", "value": {"ref": "steps.start.result"}, "next": "done"}},
            {"id": "done", "type": "send_message", "metadata": {"text": "ok"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("must not start with 'steps.'" in i for i in issues), issues)

    def test_rejects_unknown_steps_block_in_cel_and_template(self):
        blocks = [
            _start_block("done"),
            {"id": "done", "type": "send_message", "metadata": {"text": "Hi {{steps.ghost.result.text}}"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("unknown block 'steps.ghost'" in i for i in issues), issues)

    def test_rejects_unexposed_config_parameter(self):
        blocks = [
            _start_block("done"),
            {"id": "done", "type": "send_message", "metadata": {"text": "Avatar {{config.santa_avatar_id}}"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("config.santa_avatar_id" in i for i in issues), issues)

    def test_rejects_raw_responses_output_text(self):
        blocks = [
            _start_block("call"),
            {
                "id": "call",
                "type": "http",
                "metadata": {
                    "method": "POST",
                    "url": "https://api.openai.com/v1/responses",
                    "response": {"type": "json"},
                    "on": {"success": "done", "error": "err"},
                },
            },
            {"id": "done", "type": "send_message", "metadata": {"text": "{{steps.call.result.body.output_text}}"}},
            {"id": "err", "type": "send_message", "metadata": {"text": "error"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("body.output_text" in i for i in issues), issues)

    def test_rejects_unguarded_http_body_array_indexing_on_success(self):
        blocks = [
            _start_block("call"),
            {
                "id": "call",
                "type": "http",
                "metadata": {
                    "method": "POST",
                    "url": "https://api.openai.com/v1/chat/completions",
                    "response": {"type": "json"},
                    "on": {"success": "done", "error": "err"},
                },
            },
            {"id": "done", "type": "send_message", "metadata": {"text": "{{steps.call.result.body.choices[0].message.content}}"}},
            {"id": "err", "type": "send_message", "metadata": {"text": "error"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("without a guarding condition" in i for i in issues), issues)

    def test_allows_guarded_http_body_indexing(self):
        blocks = [
            _start_block("call"),
            {
                "id": "call",
                "type": "http",
                "metadata": {
                    "method": "POST",
                    "url": "https://api.openai.com/v1/chat/completions",
                    "response": {"type": "json"},
                    "on": {"success": "chk", "error": "err"},
                },
            },
            {
                "id": "chk",
                "type": "condition",
                "metadata": {
                    "cases": [{
                        "expr": "steps.call.result.body != null && has(steps.call.result.body.choices) && size(steps.call.result.body.choices) > 0",
                        "next": "done",
                    }],
                    "default": "err",
                },
            },
            {"id": "done", "type": "send_message", "metadata": {"text": "{{steps.call.result.body.choices[0].message.content}}"}},
            {"id": "err", "type": "send_message", "metadata": {"text": "error"}},
        ]
        issues = block_issues(blocks)
        self.assertEqual(issues, [])

    def test_rejects_single_slash_command_parsed_from_wait_message(self):
        blocks = [
            _start_block("w"),
            {"id": "w", "type": "wait_message", "metadata": {"scope": "run", "next": "chk"}},
            {
                "id": "chk",
                "type": "condition",
                "metadata": {
                    "cases": [{"expr": "steps.w.result.text.trim() == '/done'", "next": "done"}],
                    "default": "w",
                },
            },
            {"id": "done", "type": "send_message", "metadata": {"text": "finished"}},
        ]
        issues = block_issues(blocks)
        self.assertTrue(any("manually matches single command '/done'" in i for i in issues), issues)

    def test_decode_blocks_repairs_unescaped_inner_quotes(self):
        raw_metadata = '{"text": "Return JSON with keys "vendor" and "total" only.", "buttons": [{"label": "OK"}, {"label": "Cancel"}], "tags": ["a", "b"]}'
        result = BuildResult(
            blocks=[GeneratedBlock(id="start", type="send_message", metadata_json=raw_metadata)],
            findings=[],
        )
        blocks, issues = result.decode_blocks()
        self.assertEqual(issues, [])
        self.assertEqual(blocks[0]["metadata"]["text"], 'Return JSON with keys "vendor" and "total" only.')
        self.assertEqual(blocks[0]["metadata"]["tags"], ["a", "b"])


if __name__ == "__main__":
    unittest.main()
