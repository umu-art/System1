import argparse
import json
import logging
import os
from collections import Counter
from contextlib import contextmanager
from pathlib import Path
from time import sleep
from typing import Annotated, Literal
from uuid import uuid4

import httpx
from dotenv import load_dotenv
from pydantic import BaseModel, ConfigDict, Field, StringConstraints, ValidationError

from api_documentation import ApiResearchRequest, MAX_RESEARCH_CALLS, RESEARCH_API_TOOL, research_api
from workflow_checks import (
    CHECK_EXPRESSIONS_TOOL, EXPRESSION_CHECK_BATCHES, block_expression_issues, check_expressions, expression_checker_url,
)
from workflow_blocks import (
    BEHAVIOR_CATALOG,
    BuildResult,
    CATALOG,
    TYPE_SCHEMAS,
    configuration_fields,
    credential_fields,
    review_build,
    update_build_settings,
    workflow_behavior_blocks,
)


logger = logging.getLogger("scenario_builder.timeweb")
TIMEWEB_CONNECTION_ATTEMPTS = 5
SENSITIVE_HEADERS = {"authorization", "proxy-authorization", "cookie", "set-cookie", "api-key", "x-api-key"}


PROMPTS_DIR = Path(__file__).with_name("prompts")
AGENT_INSTRUCTIONS = (PROMPTS_DIR / "scenario_agent.md").read_text(encoding="utf-8")
VALIDATION_INSTRUCTIONS = (PROMPTS_DIR / "scenario_validation.md").read_text(encoding="utf-8")
BLOCK_BUILDER_INSTRUCTIONS = (PROMPTS_DIR / "workflow_block_builder.md").read_text(encoding="utf-8")
WORKFLOW_VALIDATION_INSTRUCTIONS = (PROMPTS_DIR / "workflow_block_validation.md").read_text(encoding="utf-8")


class Record(BaseModel):
    model_config = ConfigDict(extra="forbid")


Text = Annotated[str, StringConstraints(strip_whitespace=True, min_length=1)]


class Question(Record):
    question: Text


class Requirement(Record):
    id: Text
    text: Text
    source: Literal["owner", "proposal"]


class PRD(Record):
    title: Text
    audience: Text
    outcome: Text
    requirements: list[Requirement] = Field(min_length=1)


class Workflow(Record):
    title: Text
    trigger: Text
    outcome: Text
    requirement_ids: list[Text] = Field(min_length=1)
    workflow_id: str | None = None


class Specification(Record):
    prd: PRD
    workflows: list[Workflow] = Field(min_length=1)


class WorkflowIndexRequest(Record):
    workflow_index: int = Field(ge=0)


class WorkflowBuildSelection(WorkflowIndexRequest):
    build_id: Text


class ValidationRequest(Record):
    pass


class Validation(Record):
    specification_issues: list[Text]
    blocking_questions: list[Text]


class WorkflowIssue(Record):
    requirement_id: Text
    block_ids: list[Text]
    message: Text


class WorkflowCheck(WorkflowIssue):
    verdict: Literal["satisfied", "violated", "application_owned"]
    event: Text
    expected_behavior: Text
    observed_behavior: Text


class WorkflowValidation(Record):
    checks: list[WorkflowCheck]


TOOLS = {
    "ask_owner": (Question, "Show one question to the owner and wait for their answer."),
    "save_specification": (Specification, "Save the complete PRD and workflow map and return its revision."),
    "validate_specification": (ValidationRequest, "Review the saved PRD requirements and workflow cards against the dialogue before graph construction. Takes no arguments. Return corrections to the saved specification and questions for the owner."),
    "build_workflow_blocks": (WorkflowIndexRequest, "Generate candidate graphs and return their IDs, blocks and findings without replacing the saved graph."),
    "save_workflow_blocks": (WorkflowBuildSelection, "Save the graph you select by workflow index and build_id from the latest build result."),
    "validate_workflow_blocks": (WorkflowIndexRequest, "Review one saved block graph against its linked requirements by workflow index."),
}


def tool_schemas():
    tools = []
    for name, (model, description) in TOOLS.items():
        parameters = model.model_json_schema()
        if model is Specification:
            workflow = parameters["$defs"]["Workflow"]
            workflow["properties"]["workflow_id"].pop("default", None)
            workflow["required"].append("workflow_id")
        tools.append({"type": "function", "name": name, "description": description,
                      "strict": True, "parameters": parameters})
    return tools


def output_text(output):
    return "\n".join(
        part["text"] for item in output if item["type"] == "message"
        for part in item["content"] if part["type"] == "output_text"
    )



def structured_output(output, schema):
    # A response can contain several independent assistant messages.
    # Only consider complete JSON matching the requested schema, newest first.
    for item in reversed(output):
        if item.get("type") != "message":
            continue
        for part in reversed(item.get("content", [])):
            if part.get("type") != "output_text" or not isinstance(part.get("text"), str):
                continue
            try:
                return schema.model_validate_json(part["text"])
            except ValidationError:
                continue
    raise ValueError("No message contains valid structured output.")


def sanitize_responses_input(messages):
    if not isinstance(messages, list):
        return messages
    sanitized = []
    for item in messages:
        if not isinstance(item, dict):
            sanitized.append(item)
            continue
        item_type = item.get("type")
        if item_type == "reasoning":
            continue
        if item_type == "function_call":
            sanitized.append({
                "type": "function_call",
                "call_id": item["call_id"],
                "name": item["name"],
                "arguments": item["arguments"],
            })
        elif item_type == "function_call_output":
            sanitized.append({
                "type": "function_call_output",
                "call_id": item["call_id"],
                "output": item["output"],
            })
        elif item_type == "message" or item.get("role") == "assistant":
            content = item.get("content")
            if isinstance(content, list):
                content = "\n".join(
                    part["text"] for part in content
                    if isinstance(part, dict) and isinstance(part.get("text"), str)
                )
            if isinstance(content, str) and content:
                sanitized.append({"role": item.get("role", "assistant"), "content": content})
        else:
            sanitized.append(item)
    return sanitized


class TimewebModerationError(RuntimeError):
    pass


def log_timeweb_failure(request, operation, reason, response=None):
    authorization = request.headers.get("authorization", "")
    credential = authorization.removeprefix("Bearer ")

    def redact(value):
        return value.replace(credential, "[redacted]") if credential else value

    def safe_headers(headers):
        return [
            (name, "[redacted]" if name in SENSITIVE_HEADERS else redact(value))
            for name, value in headers.multi_items()
        ]

    if "multipart_log" in request.extensions:
        request_body = redact(json.dumps(request.extensions["multipart_log"], ensure_ascii=False))
    else:
        request_body = redact(request.content.decode("utf-8", errors="replace"))

    logger.error(
        "Timeweb operation=%s failure=%s method=%s url=%s request_headers=%s request_body=%r "
        "status=%s response_headers=%s response_body=%r",
        operation, reason, request.method, redact(str(request.url)), safe_headers(request.headers), request_body,
        response.status_code if response is not None else "no HTTP response",
        safe_headers(response.headers) if response is not None else None,
        redact(response.text) if response is not None else None,
    )


def log_timeweb_response(response, operation, reason):
    log_timeweb_failure(response.request, operation, reason, response)


class TimewebOutput(list):
    def __init__(self, items, response, operation):
        super().__init__(items)
        self.response = response
        self.operation = operation


def log_output_failure(output, reason):
    if isinstance(output, TimewebOutput):
        log_timeweb_response(output.response, output.operation, reason)


class Timeweb:
    def __init__(self, client, model):
        self.client = client
        self.model = model

    def post_json(self, endpoint, operation, **options):
        request = None
        try:
            request = self.client.build_request("POST", endpoint, **options)
            for attempt in range(1, TIMEWEB_CONNECTION_ATTEMPTS + 1):
                try:
                    result = self.client.send(request)
                    break
                except (httpx.ConnectError, httpx.ConnectTimeout) as error:
                    if attempt == TIMEWEB_CONNECTION_ATTEMPTS:
                        raise
                    logger.warning(
                        "Timeweb operation=%s failure=%s connection_attempt=%d/%d",
                        operation, type(error).__name__, attempt, TIMEWEB_CONNECTION_ATTEMPTS,
                    )
                    sleep(0.5 * 2 ** (attempt - 1))
        except (httpx.RequestError, ValueError) as error:
            if request is None:
                logger.error("Timeweb operation=%s failure=%s before request creation", operation, type(error).__name__)
            else:
                log_timeweb_failure(request, operation, type(error).__name__)
            raise RuntimeError("Timeweb request failed") from None

        try:
            result.raise_for_status()
        except httpx.HTTPStatusError:
            log_timeweb_response(result, operation, "HTTP error")
            details = None
            if result.status_code == 400:
                try:
                    payload = result.json()
                    details = payload.get("error") if isinstance(payload, dict) else None
                except ValueError:
                    pass
            if isinstance(details, dict) and "flagged by our content moderation system" in str(details.get("message", "")).lower():
                raise TimewebModerationError("Timeweb flagged the message for moderation. Rephrase it and try again.") from None
            raise RuntimeError(f"Timeweb HTTP {result.status_code}") from None

        try:
            payload = result.json()
        except ValueError:
            log_timeweb_response(result, operation, "invalid JSON")
            raise RuntimeError("Timeweb request failed") from None
        return result, payload

    def transcribe(self, audio, filename, content_type):
        operation = "audio_transcription"
        fields = {"model": "timeweb/whisper-large-v3", "response_format": "json"}
        result, payload = self.post_json(
            "audio/transcriptions", operation, data=fields,
            files={"file": (filename, audio, content_type)},
            extensions={"multipart_log": {
                **fields,
                "file": {"filename": filename, "content_type": content_type, "bytes": len(audio)},
            }},
        )
        transcript = payload.get("text") if isinstance(payload, dict) else None
        if not isinstance(transcript, str):
            log_timeweb_response(result, operation, "invalid transcription response")
            raise RuntimeError("Timeweb response has invalid transcription")
        return transcript.strip()

    def respond(self, messages, instructions, **options):
        operation = options.get("text", {}).get("format", {}).get("name", "agent_turn")
        result, payload = self.post_json("responses", operation, json={
            "model": self.model,
            "input": sanitize_responses_input(messages),
            "instructions": instructions,
            "reasoning": {"effort": "medium"},
            "store": False,
            "max_output_tokens": 12000,
            **options,
        })
        if not isinstance(payload, dict) or payload.get("status") != "completed":
            log_timeweb_response(result, operation, "incomplete response")
            raise RuntimeError("Timeweb response incomplete")
        output = payload.get("output")
        if not isinstance(output, list) or any(not isinstance(item, dict) or "type" not in item for item in output):
            log_timeweb_response(result, operation, "invalid output envelope")
            raise RuntimeError("Timeweb response has invalid output")
        for item in output:
            if item["type"] == "function_call" and not all(
                isinstance(item.get(field), str) for field in ("name", "arguments", "call_id")
            ):
                log_timeweb_response(result, operation, "invalid tool call envelope")
                raise RuntimeError("Timeweb response has invalid tool call")
        return TimewebOutput(output, result, operation)


class Agent:
    def __init__(self, respond):
        self.respond = respond
        self.http_credentials = frozenset()
        self.history = []
        self.dialog = []
        self.specification = None
        self.revision = 0
        self.validation = None
        self.workflow_builds = {}
        self.workflow_candidates = {}

    @property
    def ready(self):
        return self.validation is not None and not (self.validation.specification_issues or self.validation.blocking_questions)

    def turn(self, text):
        message = {"role": "user", "content": text}
        self.history.append(message)
        self.dialog.append(message)
        refresh_validation = self.validation is not None and not self.ready
        failed_revisions = set()
        stalled = False
        nudges = 0
        saved_this_turn = set()
        nudge_instruction = ""
        for calls in range(28):
            wrap_up = stalled or calls == 27
            if wrap_up:
                output = self.respond(
                    self.history,
                    AGENT_INSTRUCTIONS + "\nFinish this turn in plain text. Report the last saved state and any unresolved issues.",
                )
            else:
                output = self.respond(
                    self.history, AGENT_INSTRUCTIONS + nudge_instruction, tools=tool_schemas(), parallel_tool_calls=False,
                )
            nudge_instruction = ""
            self.history.extend(output)
            call = next((item for item in output if item["type"] == "function_call"), None)
            if call is None:
                remaining = self._remaining_turn_work(saved_this_turn) if not wrap_up and nudges < 3 else None
                if remaining:
                    del self.history[-len(output):]
                    nudges += 1
                    nudge_instruction = (
                        "\nDo not finish in plain text yet. Complete the remaining workflow tool calls first "
                        "(save pending candidates, build/rebuild pending workflows, repair workflow_issues, and validate): "
                        + json.dumps(remaining, ensure_ascii=False)
                    )
                    continue
                try:
                    reply = output_text(output)
                except (KeyError, TypeError) as error:
                    log_output_failure(output, "invalid assistant message")
                    raise RuntimeError("Timeweb response has invalid output") from error
                if reply:
                    self.dialog.append({"role": "assistant", "content": reply})
                else:
                    log_output_failure(output, "assistant response has no text")
                return reply
            if wrap_up:
                break
            if call["name"] == "validate_specification" and refresh_validation:
                self.validation = None
                refresh_validation = False
            prev_revision = self.revision
            question = self.execute(call, output)
            if call["name"] == "save_specification" and self.revision != prev_revision:
                saved_this_turn.clear()
            elif call["name"] == "save_workflow_blocks":
                try:
                    saved_this_turn.add(json.loads(call["arguments"]).get("workflow_index"))
                except (ValueError, TypeError, AttributeError):
                    pass
            if question:
                self.dialog.append({"role": "assistant", "content": question})
                return question
            if call["name"] == "validate_specification" and self.validation is not None and not self.ready:
                stalled = self.revision in failed_revisions
                failed_revisions.add(self.revision)
                stalled = stalled or len(failed_revisions) >= 3
        log_output_failure(output, "model did not finish the turn")
        raise RuntimeError("The model did not finish the turn.")

    def _remaining_turn_work(self, saved_this_turn):
        if not self.ready or not self.specification or not (self.workflow_builds or self.workflow_candidates):
            return None
        progress = self.workflow_progress()
        unbuilt = [
            item for item in progress["workflows_without_blocks"]
            if item["workflow_index"] not in saved_this_turn
        ]
        remaining = {
            key: value
            for key, value in (
                ("workflows_to_save", progress["workflows_to_save"]),
                ("workflows_without_blocks", unbuilt),
                ("workflows_to_validate", progress["workflows_to_validate"]),
                ("workflows_to_repair", progress["workflows_to_repair"]),
            )
            if value
        }
        return remaining or None

    def execute(self, call, output=None):
        name = call["name"]
        result = {}
        question = None
        try:
            arguments = TOOLS[name][0].model_validate_json(call["arguments"])
            if name == "ask_owner":
                question = arguments.question
            elif name == "save_specification":
                result = self.save_specification(arguments)
            elif name == "validate_specification":
                result = self.validate_specification()
            elif name == "build_workflow_blocks":
                result = {**self.build_workflow_blocks(arguments.workflow_index), **self.workflow_progress()}
            elif name == "save_workflow_blocks":
                result = {**self.save_workflow_blocks(arguments.workflow_index, arguments.build_id), **self.workflow_progress()}
            elif name == "validate_workflow_blocks":
                result = {**self.validate_workflow_blocks(arguments.workflow_index), **self.workflow_progress()}
        except KeyError:
            log_output_failure(output, "unknown tool or missing tool field")
            result = {"error": "Unknown tool"}
        except ValidationError:
            log_output_failure(output, "invalid tool arguments")
            result = {"error": "Arguments do not match the tool schema"}
        except TimewebModerationError:
            raise
        except ValueError as error:
            log_output_failure(output, "tool rejected its arguments")
            result = {"error": str(error)}
        except RuntimeError as error:
            result = {"error": str(error)}

        self.history.append({
            "type": "function_call_output", "call_id": call["call_id"],
            "output": json.dumps(result, ensure_ascii=False),
        })
        return question

    def save_specification(self, specification):
        previous = {
            card.workflow_id: card for card in self.specification.workflows
        } if self.specification else {}
        supplied = [card.workflow_id for card in specification.workflows if card.workflow_id is not None]
        used = set(supplied)
        if len(used) != len(supplied) or used - previous.keys():
            raise ValueError("Use each existing workflow_id at most once and pass null for a new workflow.")

        cards = []
        for card in specification.workflows:
            if card.workflow_id is None:
                # A legacy payload without IDs can keep an unchanged card.
                workflow_id = next((
                    key for key, old in previous.items()
                    if key not in used and old.model_copy(update={"workflow_id": None}) == card
                ), None)
                workflow_id = workflow_id or str(uuid4())
                used.add(workflow_id)
                card = card.model_copy(update={"workflow_id": workflow_id})
            cards.append(card)
        specification = specification.model_copy(update={"workflows": cards})
        result = {
            "workflows": [
                {"workflow_id": card.workflow_id, "title": card.title, "trigger": card.trigger}
                for card in cards
            ],
        }
        if specification == self.specification:
            return {"revision": self.revision, **result}
        requirements = {item.id: item for item in specification.prd.requirements}
        if len(requirements) != len(specification.prd.requirements):
            raise ValueError("Requirement IDs must be unique")
        for item in specification.workflows:
            if not requirements.keys() >= set(item.requirement_ids):
                raise ValueError(f"Workflow {item.title!r} references an unknown requirement")

        old_requirements = {item.id: item for item in self.specification.prd.requirements} if self.specification else {}
        current_ids = {card.workflow_id for card in cards}
        review_invalidated = any(
            build["blocks"] for workflow_id, build in self.workflow_builds.items() if workflow_id not in current_ids
        )
        builds = {}
        for card in cards:
            workflow_id = card.workflow_id
            build = self.workflow_builds.get(workflow_id)
            if build is None:
                continue
            if previous.get(workflow_id) != card or any(
                requirements[requirement_id] != old_requirements.get(requirement_id)
                for requirement_id in card.requirement_ids
            ):
                review_invalidated = review_invalidated or bool(build["blocks"])
                build = review_build({
                    **build, "title": card.title, "needs_rebuild": True, "rebuild_issues": [],
                    "workflow_issues": None, "dialog_size": None, "semantic_repair_turn": None, "semantic_repair_count": 0,
                })
            builds[workflow_id] = build

        self.specification = specification
        self.workflow_builds = builds
        self.workflow_candidates = {}
        if review_invalidated:
            self.invalidate_workflow_reviews()
        self.validation = None
        self.revision += 1
        return {"revision": self.revision, **result}

    def workflow_requirements(self, workflow):
        return [
            rule.model_dump() for rule in self.specification.prd.requirements
            if rule.id in workflow.requirement_ids
        ]

    def related_workflow_graphs(self, workflow_index):
        graphs = []
        for index, workflow in enumerate(self.specification.workflows):
            if index == workflow_index:
                continue
            build = self.workflow_builds.get(workflow.workflow_id)
            if not build or not build["blocks"] or build.get("needs_rebuild"):
                continue
            graphs.append({
                "workflow": workflow.model_dump(),
                "structure_valid": not build["summary"]["block_issues"],
                "blocks": workflow_behavior_blocks([
                    block for block in build["blocks"] if block["type"] in TYPE_SCHEMAS
                ]),
            })
        return graphs

    @staticmethod
    def _dialog_roots(blocks):
        text = json.dumps(blocks or [], ensure_ascii=False)
        items = set()
        for token in text.split("dialog.")[1:]:
            name = []
            for ch in token:
                if ch.isalnum() or ch == "_":
                    name.append(ch)
                else:
                    break
            if name:
                items.add("".join(name))
        return items

    def invalidate_workflow_reviews(self, changed_key=None, changed_blocks=None, is_repair_with_same_dialog_keys=False):
        if changed_key is None or not self.specification:
            self.workflow_builds = {
                key: review_build({**build, "workflow_issues": None}) if build.get("workflow_issues") is not None else build
                for key, build in self.workflow_builds.items()
            }
            return
        if is_repair_with_same_dialog_keys:
            self.workflow_builds = {
                key: (
                    review_build({**build, "workflow_issues": None})
                    if key == changed_key and build.get("workflow_issues") is not None
                    else build
                )
                for key, build in self.workflow_builds.items()
            }
            return
        reqs_by_key = {
            card.workflow_id: set(card.requirement_ids)
            for card in self.specification.workflows
        }
        changed_reqs = reqs_by_key.get(changed_key, set())
        changed_uses_dialog = "dialog." in json.dumps(changed_blocks or [], ensure_ascii=False)
        self.workflow_builds = {
            key: (
                review_build({**build, "workflow_issues": None})
                if build.get("workflow_issues") is not None and (
                    key == changed_key
                    or bool(changed_reqs & reqs_by_key.get(key, set()))
                    or changed_uses_dialog
                    or "dialog." in json.dumps(build.get("blocks") or [], ensure_ascii=False)
                )
                else build
            )
            for key, build in self.workflow_builds.items()
        }

    def build_workflow_blocks(self, workflow_index):
        if not self.ready:
            raise ValueError("Validate the current specification and resolve its findings before building blocks.")
        workflows = self.specification.workflows
        if not 0 <= workflow_index < len(workflows):
            raise ValueError("Use a workflow index from the latest validation result.")
        workflow = workflows[workflow_index]
        key = workflow.workflow_id
        if key in self.workflow_candidates:
            return self.workflow_selection(workflow)
        previous = self.workflow_builds.get(key)
        dialogue_size = len(self.dialog)
        reported_issues = previous["summary"]["workflow_issues"] if previous else None
        repairs_this_turn = (
            previous.get("semantic_repair_count", 0)
            if previous and previous.get("semantic_repair_turn") == dialogue_size
            else 0
        )
        repair_requested = previous is not None and repairs_this_turn < 3
        if previous and (
            (previous["summary"]["status"] == "ready" and not repair_requested)
            or (previous["dialog_size"] == dialogue_size and not repair_requested)
            or (
                previous.get("expression_check_pending") and not previous.get("needs_rebuild")
                and not previous["summary"]["block_issues"]
            )
        ):
            return previous["summary"]
        context = {
            "initial_dialog": self.dialog[:1],
            "recent_dialog": self.dialog[-2:],
            "prd_summary": {
                "title": self.specification.prd.title,
                "audience": self.specification.prd.audience,
                "outcome": self.specification.prd.outcome,
            },
            "previous_blocks": [
                {**block, "metadata": {
                    name: value for name, value in block["metadata"].items()
                    if name not in previous["settings"].get(block["id"], {})
                }}
                for block in previous["blocks"]
            ] if previous else [],
            "validation_issues": previous["summary"]["block_issues"] if previous else [],
            "previous_workflow_issues": reported_issues or [],
            "related_workflows": self.related_workflow_graphs(workflow_index),
            "workflow": workflow.model_dump(),
            "requirements": self.workflow_requirements(workflow),
            "catalog": [entry for entry in CATALOG if entry["schema"].get("x-s1-copilot-new-build", True)],
        }
        if previous and previous.get("api_research"):
            context["api_research"] = previous["api_research"]
        research_calls = {}
        candidate = self.generate_workflow_blocks(workflow, context, research_calls)
        generated = [("generated", candidate)]
        issues = candidate["summary"]["block_issues"]
        if issues:
            repair_context = {
                **context,
                "previous_blocks": candidate["blocks"] or context["previous_blocks"],
                "previous_findings": candidate["summary"]["findings"],
                "validation_issues": issues,
                "api_research": candidate["api_research"],
            }
            if candidate.get("invalid_output"):
                repair_context["invalid_output"] = candidate["invalid_output"]
            if candidate.get("raw_blocks"):
                repair_context["raw_attempted_blocks"] = candidate["raw_blocks"]
            try:
                repaired = self.generate_workflow_blocks(workflow, repair_context, research_calls)
            except RuntimeError as error:
                candidate = review_build({
                    **candidate, "source_issues": [
                        *candidate["source_issues"], f"The repair attempt failed: {error}",
                    ],
                })
                generated[0] = ("generated", candidate)
            else:
                generated.append(("repair", repaired))

        options = []
        if previous and previous["blocks"]:
            options.append(("existing", previous))
        errors = []
        for source, build in generated:
            if not build["blocks"]:
                errors.append({
                    "source": source, "summary": build["summary"],
                    **({"invalid_output": build["invalid_output"]} if build.get("invalid_output") else {}),
                })
                continue
            build = self.preserve_build_settings(build, previous)
            options.append((source, {**build, "id": str(uuid4())}))

        if not options:
            return {**generated[-1][1]["summary"], "build_errors": errors}
        self.workflow_candidates = {
            **self.workflow_candidates, key: {
                "options": options, "errors": errors,
                "semantic_repair_turn": dialogue_size if repair_requested else (
                    previous.get("semantic_repair_turn") if previous else None
                ),
                "semantic_repair_count": repairs_this_turn + int(repair_requested),
            },
        }
        return self.workflow_selection(workflow)

    def workflow_selection(self, workflow):
        selection = self.workflow_candidates[workflow.workflow_id]
        return {
            "workflow": workflow.title, "status": "selection_required",
            "candidates": [
                {
                    "build_id": build["id"], "source": source,
                    "summary": build["summary"], "blocks": build["blocks"],
                }
                for source, build in selection["options"]
            ],
            "build_errors": selection["errors"],
        }

    def preserve_build_settings(self, candidate, previous):
        if previous:
            old_blocks = {block["id"]: block for block in previous["blocks"]}
            for block in candidate["blocks"]:
                block_id = block["id"]
                old_block = old_blocks.get(block_id)
                if not old_block or old_block["type"] != block["type"]:
                    continue
                fields = configuration_fields(block)
                same_endpoint = old_block["metadata"].get("url") == block["metadata"].get("url")
                settings = {
                    name: value for name, value in previous["settings"].get(block_id, {}).items()
                    if name in fields and (len(fields[name]) == 1 or same_endpoint)
                }
                if settings:
                    candidate = update_build_settings(candidate, block_id, settings)
        return review_build({**candidate, "http_credentials": self.http_credentials})

    def save_workflow_blocks(self, workflow_index, build_id):
        if not self.ready or not 0 <= workflow_index < len(self.specification.workflows):
            raise ValueError("Use a workflow index from the latest validated specification.")
        key = self.specification.workflows[workflow_index].workflow_id
        selection = self.workflow_candidates.get(key)
        selected = next((
            (source, build) for source, build in selection["options"] if build["id"] == build_id
        ), None) if selection else None
        if selected is None:
            raise ValueError("Choose a build_id from the latest build result for this workflow.")

        source, candidate = selected
        previous = self.workflow_builds.get(key)
        if source == "existing":
            candidate = previous
            if candidate.get("needs_rebuild"):
                failed_summaries = [
                    build["summary"] for origin, build in selection["options"] if origin != "existing"
                ] + [error["summary"] for error in selection["errors"]]
                rebuild_issues = [
                    issue for summary in failed_summaries for issue in summary["block_issues"]
                ]
                candidate = review_build({**candidate, "rebuild_issues": list(dict.fromkeys(rebuild_issues))})
        else:
            candidate = self.preserve_build_settings(candidate, previous)
            previous_blocks = previous["blocks"] if previous else []
            if candidate["blocks"] != previous_blocks or (
                previous and (
                    previous.get("needs_rebuild")
                    or bool(candidate["summary"]["block_issues"]) != bool(previous["summary"]["block_issues"])
                )
            ):
                self.invalidate_workflow_reviews(
                    changed_key=key,
                    changed_blocks=candidate["blocks"] + previous_blocks,
                    is_repair_with_same_dialog_keys=(
                        bool(previous_blocks)
                        and not (previous and previous.get("needs_rebuild"))
                        and self._dialog_roots(candidate["blocks"]) == self._dialog_roots(previous_blocks)
                    ),
                )

        saved = {
            **candidate, "dialog_size": len(self.dialog),
            "semantic_repair_turn": selection["semantic_repair_turn"],
            "semantic_repair_count": selection["semantic_repair_count"],
        }
        self.workflow_builds = {**self.workflow_builds, key: saved}
        self.workflow_candidates = {
            workflow_id: pending for workflow_id, pending in self.workflow_candidates.items()
            if workflow_id != key
        }
        return saved["summary"]

    def respond_to_workflow(self, context, instructions, schema, research=None, research_budget=0,
                            expression_evidence=None):
        messages = [{"role": "user", "content": json.dumps(context, ensure_ascii=False)}]
        check_budget = EXPRESSION_CHECK_BATCHES if expression_checker_url() else 0
        tool_rounds = research_budget + check_budget
        for attempt in range(tool_rounds + 1):
            tools = []
            if attempt < tool_rounds:
                if research_budget:
                    tools.append(RESEARCH_API_TOOL)
                if check_budget:
                    tools.append(CHECK_EXPRESSIONS_TOOL)
            options = {"tools": tools, "parallel_tool_calls": False} if tools else {}
            output = self.respond(messages, instructions, text={"format": schema}, **options)
            calls = [item for item in output if item["type"] == "function_call"]
            if not calls or not tools:
                return output
            messages.extend(output)
            for call in calls:
                if call["name"] == RESEARCH_API_TOOL["name"] and research_budget:
                    research_budget -= 1
                    result = research(call)
                elif call["name"] == CHECK_EXPRESSIONS_TOOL["name"] and check_budget:
                    check_budget -= 1
                    result = check_expressions(call["arguments"])
                    if expression_evidence is not None:
                        expression_evidence.extend(result.get("cases", []))
                else:
                    result = {"error": "This tool is unavailable. Use the existing evidence and return your result."}
                messages.append({
                    "type": "function_call_output", "call_id": call["call_id"],
                    "output": json.dumps(result, ensure_ascii=False),
                })

    def generate_workflow_blocks(self, workflow, context, research_calls):
        evidence = list(context.get("api_research", []))

        def research(call):
            result = self.research_workflow_api(call, research_calls)
            if result.get("sources") and result not in evidence:
                evidence.append(result)
            return result

        schema = {"type": "json_schema", "name": "workflow_blocks", "strict": True,
                  "schema": BuildResult.model_json_schema()}
        expression_evidence = []
        output = self.respond_to_workflow(
            context, BLOCK_BUILDER_INSTRUCTIONS, schema, research, MAX_RESEARCH_CALLS - len(research_calls),
            expression_evidence,
        )
        try:
            build = structured_output(output, BuildResult)
        except (ValueError, KeyError, TypeError):
            build = None
            blocks, findings = [], []
            source_issues = ["The builder returned invalid structured output. Return blocks and findings matching the output schema."]
        else:
            blocks, decode_issues = build.decode_blocks()
            findings, finding_issues = build.check_findings(workflow.requirement_ids)
            source_issues = decode_issues + finding_issues
        available_types = {entry["type"] for entry in context["catalog"]}
        source_issues.extend(
            f"{block['id']}: {block['type']} is unavailable in new Copilot graphs. Use http for external calls."
            for block in blocks
            if block["type"] in TYPE_SCHEMAS and block["type"] not in available_types
        )
        expression_issues = block_expression_issues(blocks)
        source_issues.extend(expression_issues or [])
        block_ids = Counter(block["id"] for block in blocks)
        configuration = {
            block["id"] for block in blocks
            if block_ids[block["id"]] == 1 and block["type"] in available_types
            and (configuration_fields(block) or credential_fields(block))
        }
        candidate = review_build({
            "title": workflow.title, "blocks": blocks, "findings": findings, "source_issues": source_issues,
            "configuration": configuration, "settings": {}, "api_research": evidence[-MAX_RESEARCH_CALLS:],
            "expression_evidence": expression_evidence,
            "expression_check_pending": expression_issues is None,
            "expression_check_turn": len(self.dialog),
            "http_credentials": self.http_credentials,
        })
        if build is None:
            candidate["invalid_output"] = [
                part["text"] for item in output if item.get("type") == "message"
                for part in item.get("content", [])
                if part.get("type") == "output_text" and isinstance(part.get("text"), str)
            ]
        elif decode_issues:
            candidate["raw_blocks"] = [item.model_dump() for item in build.blocks]
        if candidate["summary"]["block_issues"]:
            log_output_failure(output, "workflow graph or findings failed validation")
        return candidate

    def research_workflow_api(self, call, research_calls):
        if call["name"] != RESEARCH_API_TOOL["name"]:
            return {"error": "Unknown API documentation tool."}
        try:
            arguments = ApiResearchRequest.model_validate_json(call["arguments"])
            cache_key = arguments.model_dump_json()
            if cache_key not in research_calls:
                if len(research_calls) >= MAX_RESEARCH_CALLS:
                    return {"error": "The API documentation lookup limit for this build was reached."}
                research_calls[cache_key] = research_api(arguments)
            return research_calls[cache_key]
        except ValueError:
            return {"error": "Invalid documentation lookup. Use a short technical query and a public documentation URL or library/version."}

    def validate_workflow_blocks(self, workflow_index):
        if not self.ready:
            raise ValueError("Validate the current specification before reviewing its blocks.")
        workflows = self.specification.workflows
        if not 0 <= workflow_index < len(workflows):
            raise ValueError("Use a workflow index from the latest validation result.")
        workflow = workflows[workflow_index]
        key = workflow.workflow_id
        if key in self.workflow_candidates:
            raise ValueError("Select and save a candidate graph before reviewing it.")
        build = self.workflow_builds.get(key)
        if build and build.get("needs_rebuild"):
            raise ValueError("Update the saved graph for the latest requirements before reviewing it.")
        if not build or not build["blocks"] or build["summary"]["block_issues"]:
            raise ValueError("Build a structurally valid block graph first.")
        if build.get("expression_check_pending"):
            dialogue_size = len(self.dialog)
            if build["expression_check_turn"] == dialogue_size:
                return build["summary"]
            expression_issues = block_expression_issues(build["blocks"])
            build = review_build({
                **build, "expression_check_pending": expression_issues is None,
                "expression_check_turn": dialogue_size,
                "source_issues": [*build["source_issues"], *(expression_issues or [])],
            })
            self.workflow_builds = {**self.workflow_builds, key: build}
            if expression_issues is None or build["summary"]["block_issues"]:
                return build["summary"]
        if build.get("workflow_issues") is not None:
            return build["summary"]
        missing_capability_ids = {
            finding["requirement_id"]
            for finding in build.get("findings", [])
            if finding.get("kind") == "missing_capability"
        }
        requirements = [
            rule for rule in self.workflow_requirements(workflow)
            if rule["id"] not in missing_capability_ids
        ]
        if not requirements:
            checked = review_build({**build, "workflow_issues": []})
            self.workflow_builds = {**self.workflow_builds, key: checked}
            return checked["summary"]
        blocks = workflow_behavior_blocks(build["blocks"])
        related_workflows = self.related_workflow_graphs(workflow_index)
        used_types = {block["type"] for block in blocks}
        used_types.update(block["type"] for related in related_workflows for block in related["blocks"])
        context = {
            "initial_dialog": self.dialog[:1],
            "workflow": workflow.model_dump(),
            "requirements": requirements,
            "catalog": [entry for entry in BEHAVIOR_CATALOG if entry["type"] in used_types],
            "blocks": blocks,
            "related_workflows": related_workflows,
        }
        if build.get("api_research"):
            context["api_research"] = build["api_research"]
        if build.get("expression_evidence"):
            context["expression_evidence"] = build["expression_evidence"]
        output = self.respond_to_workflow(
            context, WORKFLOW_VALIDATION_INSTRUCTIONS,
            {"type": "json_schema", "name": "workflow_validation", "strict": True,
             "schema": WorkflowValidation.model_json_schema()},
        )
        try:
            validation = structured_output(output, WorkflowValidation)
            block_ids = {block["id"] for block in build["blocks"]}
            for check in validation.checks:
                if check.requirement_id not in workflow.requirement_ids or set(check.block_ids) - block_ids:
                    raise ValueError("Unknown requirement or block ID.")
        except (ValueError, KeyError, TypeError) as error:
            log_output_failure(output, "invalid workflow validation output")
            raise RuntimeError("The workflow validator returned invalid findings.") from error

        issues = [
            check.model_dump(include=set(WorkflowIssue.model_fields))
            for check in validation.checks
            if check.verdict == "violated"
            and check.expected_behavior != check.observed_behavior
            and check.requirement_id not in missing_capability_ids
        ]
        checked = review_build({**build, "workflow_issues": issues})
        self.workflow_builds = {**self.workflow_builds, key: checked}
        return checked["summary"]

    def validate_specification(self):
        if self.specification is None:
            raise ValueError("Save a specification before validating it")
        if self.validation is None:
            context = {
                "dialog": self.dialog,
                "specification": self.specification.model_dump(),
                "review_stage": "product_requirements_before_block_construction",
            }
            output = self.respond(
                [{"role": "user", "content": json.dumps(context, ensure_ascii=False)}],
                VALIDATION_INSTRUCTIONS,
                text={"format": {"type": "json_schema", "name": "validation", "strict": True,
                                 "schema": Validation.model_json_schema()}},
            )
            try:
                self.validation = structured_output(output, Validation)
            except (ValueError, KeyError, TypeError) as error:
                log_output_failure(output, "invalid specification validation output")
                raise RuntimeError("The validator returned invalid structured output.") from error
        result = {"revision": self.revision, **self.validation.model_dump()}
        return {**result, **self.workflow_progress()} if self.ready else result

    def workflow_progress(self):
        pending = []
        to_validate = []
        to_save = []
        to_repair = []
        dialogue_size = len(self.dialog)
        for index, workflow in enumerate(self.specification.workflows):
            build = self.workflow_builds.get(workflow.workflow_id)
            item = {"workflow_index": index, "title": workflow.title}
            if workflow.workflow_id in self.workflow_candidates:
                to_save.append(item)
                continue
            if (
                build and build["blocks"] and not build.get("needs_rebuild")
                and not build["summary"]["block_issues"] and build.get("workflow_issues") is None
            ):
                if not build.get("expression_check_pending") or build["expression_check_turn"] != dialogue_size:
                    to_validate.append(item)
            elif not build or (
                build["summary"]["status"] != "ready"
                and (
                    not build["blocks"] or build.get("needs_rebuild") or build["summary"]["block_issues"]
                    or any(finding["kind"] not in ("api_documentation", "integration_configuration")
                           for finding in build["summary"]["findings"])
                )
            ):
                pending.append(item)
            if (
                build and build["blocks"] and not build.get("needs_rebuild")
                and not build["summary"]["block_issues"] and build.get("workflow_issues")
            ):
                repairs_this_turn = (
                    build.get("semantic_repair_count", 0)
                    if build.get("semantic_repair_turn") == dialogue_size
                    else 0
                )
                if repairs_this_turn < 2:
                    to_repair.append(item)
        return {
            "workflows_without_blocks": pending,
            "workflows_to_save": to_save,
            "workflows_to_validate": to_validate,
            "workflows_to_repair": to_repair,
        }


@contextmanager
def timeweb_session():
    key = os.getenv("OPENAI_API_KEY")
    if not key:
        raise RuntimeError("OPENAI_API_KEY не задан.")
    model = os.getenv("TIMEWEB_MODEL", "openai/gpt-6-luna")
    base_url = os.getenv("TIMEWEB_BASE_URL", "https://api.timeweb.ai/v1").rstrip("/")
    with httpx.Client(
        base_url=base_url + "/", headers={"Authorization": f"Bearer {key}"},
        timeout=httpx.Timeout(120, connect=5),
    ) as client:
        yield Timeweb(client, model)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--trace", action="store_true", help="Show tool calls")
    args = parser.parse_args()
    logging.basicConfig(
        level=logging.INFO if args.trace else logging.WARNING,
        format="%(asctime)s %(levelname)s %(message)s",
    )
    load_dotenv(Path(__file__).with_name(".env"))
    with timeweb_session() as provider:
        agent = Agent(provider.respond)
        print("System1 · /exit")
        try:
            while True:
                text = input("> ").strip()
                if text == "/exit":
                    break
                if not text:
                    continue
                start = len(agent.history)
                revision, was_ready = agent.revision, agent.ready
                reply = agent.turn(text)
                if args.trace:
                    for item in agent.history[start:]:
                        if item.get("type") == "function_call":
                            logger.info("Tool call: %s", item["name"])
                print(reply)
                if agent.revision != revision or (agent.ready and not was_ready):
                    print(f"Specification #{agent.revision}")
                    print(agent.specification.model_dump_json(indent=2))
        except (EOFError, KeyboardInterrupt):
            return


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as error:
        raise SystemExit(str(error)) from None
