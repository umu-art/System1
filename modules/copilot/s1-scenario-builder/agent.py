import argparse
import json
import logging
import os
from collections import Counter
from contextlib import contextmanager
from pathlib import Path
from typing import Annotated, Literal
from uuid import uuid4

import httpx
from dotenv import load_dotenv
from pydantic import BaseModel, ConfigDict, Field, StringConstraints, ValidationError

from components import extract, instance
from workflow_blocks import (
    BEHAVIOR_CATALOG,
    BuildResult,
    CATALOG,
    CONFIGURATION_FIELDS,
    TYPE_SCHEMAS,
    review_build,
    update_build_settings,
    workflow_behavior_blocks,
)


logger = logging.getLogger("scenario_builder.timeweb")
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


class PublicSetting(Record):
    name: Text
    title: Text
    block: Text
    field: Text


class ExtractComponent(WorkflowIndexRequest):
    name: Text
    description: Text
    instance_id: Text
    version: int = Field(ge=1)
    block_ids: list[Text] = Field(min_length=1)
    settings: list[PublicSetting]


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
    "get_workflow_graph": (WorkflowIndexRequest, "Read the current authored graph with block IDs, behaviour fields and component interfaces."),
    "extract_component": (ExtractComponent, "Group selected blocks in an existing build and expose selected metadata fields by JSON pointer."),
    "build_workflow_blocks": (WorkflowIndexRequest, "Build or revise one graph from the validated specification by workflow index."),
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


class TimewebModerationError(RuntimeError):
    pass


def log_timeweb_response(response, operation, reason):
    authorization = response.request.headers.get("authorization", "")
    credential = authorization.removeprefix("Bearer ")

    def redact(value):
        return value.replace(credential, "[redacted]") if credential else value

    headers = [
        (name, "[redacted]" if name in SENSITIVE_HEADERS else redact(value))
        for name, value in response.headers.multi_items()
    ]
    logger.error(
        "Timeweb operation=%s failure=%s status=%d headers=%s body=%r",
        operation, reason, response.status_code, headers, redact(response.text),
    )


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

    def post_json(self, endpoint, operation, **request):
        try:
            result = self.client.post(endpoint, **request)
        except (httpx.RequestError, ValueError) as error:
            logger.error("Timeweb operation=%s failure=%s (no HTTP response)", operation, type(error).__name__)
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
        result, payload = self.post_json(
            "audio/transcriptions", operation,
            data={"model": "timeweb/whisper-large-v3", "response_format": "json"},
            files={"file": (filename, audio, content_type)},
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
            "input": messages,
            "instructions": instructions,
            "reasoning": {"effort": "none"},
            "store": False,
            "max_output_tokens": 4000,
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
    def __init__(self, respond, published_components=None):
        self.published_components = published_components
        self.respond = respond
        self.history = []
        self.dialog = []
        self.specification = None
        self.revision = 0
        self.validation = None
        self.workflow_builds = {}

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
        for calls in range(11):
            wrap_up = stalled or calls == 10
            if wrap_up:
                output = self.respond(
                    self.history,
                    AGENT_INSTRUCTIONS + "\nFinish this turn in plain text. Report the last saved state and any unresolved issues.",
                )
            else:
                output = self.respond(
                    self.history, AGENT_INSTRUCTIONS, tools=tool_schemas(), parallel_tool_calls=False,
                )
            self.history.extend(output)
            call = next((item for item in output if item["type"] == "function_call"), None)
            if call is None:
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
            question = self.execute(call, output)
            if question:
                self.dialog.append({"role": "assistant", "content": question})
                return question
            if call["name"] == "validate_specification" and self.validation is not None and not self.ready:
                stalled = self.revision in failed_revisions
                failed_revisions.add(self.revision)
                stalled = stalled or len(failed_revisions) >= 3
        log_output_failure(output, "model did not finish the turn")
        raise RuntimeError("The model did not finish the turn.")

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
            elif name == "get_workflow_graph":
                if not self.specification or arguments.workflow_index >= len(self.specification.workflows):
                    raise ValueError("Unknown workflow index")
                build = self.workflow_builds.get(self.workflow_key(self.specification.workflows[arguments.workflow_index]))
                result = {"blocks": workflow_behavior_blocks(build["blocks"])} if build else {"blocks": []}
            elif name == "extract_component":
                result = self.extract_component(arguments)
            elif name == "build_workflow_blocks":
                result = self.build_workflow_blocks(arguments.workflow_index)
            elif name == "validate_workflow_blocks":
                result = self.validate_workflow_blocks(arguments.workflow_index)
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
        ids = [item.id for item in specification.prd.requirements]
        if len(set(ids)) != len(ids):
            raise ValueError("Requirement IDs must be unique")
        for item in specification.workflows:
            if not set(item.requirement_ids).issubset(ids):
                raise ValueError(f"Workflow {item.title!r} references an unknown requirement")
        self.specification = specification
        current_keys = {self.workflow_key(workflow) for workflow in specification.workflows}
        self.workflow_builds = {key: graph for key, graph in self.workflow_builds.items() if key in current_keys}
        self.validation = None
        self.revision += 1
        return {"revision": self.revision, **result}

    def workflow_requirements(self, workflow):
        return [
            rule.model_dump() for rule in self.specification.prd.requirements
            if rule.id in workflow.requirement_ids
        ]

    def workflow_key(self, workflow):
        return json.dumps(
            [workflow.model_dump(), self.workflow_requirements(workflow)],
            ensure_ascii=False, sort_keys=True,
        )

    def component_library(self):
        published = self.published_components() if self.published_components else []
        library = {(d["name"], d["version"]): d for d in published}

        def collect(blocks):
            for block in blocks:
                if instance(block):
                    definition = block["metadata"]["definition"]
                    library[(definition["name"], definition["version"])] = definition
                    collect(definition["blocks"])
        for build in self.workflow_builds.values():
            if not build["summary"]["block_issues"]:
                collect(build["blocks"])
        return list(library.values())

    def extract_component(self, request):
        if not self.specification or request.workflow_index >= len(self.specification.workflows):
            raise ValueError("Unknown workflow index")
        key = self.workflow_key(self.specification.workflows[request.workflow_index])
        build = self.workflow_builds.get(key)
        if not build or build["summary"]["block_issues"]:
            raise ValueError("Build a valid graph before extracting a component")
        if request.name in TYPE_SCHEMAS or any(d["name"] == request.name and d["version"] == request.version
                                                for d in self.component_library()):
            raise ValueError("Choose an unused component name/version")
        if set(request.block_ids) & build["configuration"]:
            raise ValueError("Resolve integration settings outside the selected group")
        blocks = extract(build["blocks"], request)
        candidate = review_build({**build, "id": str(uuid4()), "blocks": blocks, "workflow_issues": None})
        if issues := candidate["summary"]["block_issues"]:
            raise ValueError("; ".join(issues))
        self.workflow_builds = {**self.workflow_builds, key: candidate}
        return candidate["summary"]

    def build_workflow_blocks(self, workflow_index):
        if not self.ready:
            raise ValueError("Validate the current specification and resolve its findings before building blocks.")
        workflows = self.specification.workflows
        if not 0 <= workflow_index < len(workflows):
            raise ValueError("Use a workflow index from the latest validation result.")
        workflow = workflows[workflow_index]
        key = self.workflow_key(workflow)
        previous = self.workflow_builds.get(key)
        dialogue_size = len(self.dialog)
        reported_issues = previous["summary"]["workflow_issues"] if previous else None
        repair_requested = bool(reported_issues) and previous.get("semantic_repair_turn") != dialogue_size
        if previous and (
            previous["summary"]["status"] == "ready"
            or (previous["dialog_size"] == dialogue_size and not repair_requested)
        ):
            return previous["summary"]
        context = {
            "recent_dialog": self.dialog[-2:],
            "previous_blocks": [
                {**block, "metadata": {
                    name: value for name, value in block["metadata"].items()
                    if name not in previous["settings"].get(block["id"], {})
                }}
                for block in previous["blocks"]
            ] if previous else [],
            "previous_workflow_issues": reported_issues or [],
            "workflow": workflow.model_dump(),
            "requirements": self.workflow_requirements(workflow),
            "catalog": CATALOG,
            "components": self.component_library(),
        }
        candidate = self.generate_workflow_blocks(workflow, context)
        issues = candidate["summary"]["block_issues"]
        if issues:
            repair_context = {
                **context,
                "previous_blocks": candidate["blocks"],
                "previous_findings": candidate["summary"]["findings"],
                "validation_issues": issues,
            }
            try:
                repaired = self.generate_workflow_blocks(workflow, repair_context)
            except RuntimeError as error:
                note = f"The repair attempt failed: {error}"
                issues.append(note)
                candidate["source_issues"].append(note)
            else:
                repaired_issues = repaired["summary"]["block_issues"]
                if (
                    (repaired["blocks"] or not candidate["blocks"])
                    and len(repaired_issues) <= len(issues)
                ):
                    candidate = repaired
        if previous:
            previous_types = {block["id"]: block["type"] for block in previous["blocks"]}
            for block in candidate["blocks"]:
                block_id = block["id"]
                settings = previous["settings"].get(block_id)
                if settings and previous_types.get(block_id) == block["type"]:
                    candidate["configuration"].add(block_id)
                    candidate = update_build_settings(candidate, block_id, settings)
        self.workflow_builds = {
            **self.workflow_builds, key: {
                **candidate, "id": str(uuid4()), "dialog_size": dialogue_size,
                "semantic_repair_turn": dialogue_size if repair_requested else None,
            },
        }
        return candidate["summary"]

    def generate_workflow_blocks(self, workflow, context):
        output = self.respond(
            [{"role": "user", "content": json.dumps(context, ensure_ascii=False)}],
            BLOCK_BUILDER_INSTRUCTIONS,
            text={"format": {"type": "json_schema", "name": "workflow_blocks", "strict": True,
                             "schema": BuildResult.model_json_schema()}},
        )
        try:
            build = BuildResult.model_validate_json(output_text(output))
        except (ValidationError, KeyError, TypeError):
            blocks, findings = [], []
            source_issues = ["The builder returned invalid structured output. Return blocks and findings matching the output schema."]
        else:
            blocks, decode_issues = build.decode_blocks(context.get("components", []))
            findings, finding_issues = build.check_findings(workflow.requirement_ids)
            source_issues = decode_issues + finding_issues
        requested_types = {
            block_type for finding in findings if finding["kind"] == "integration_configuration"
            for block_type in finding["catalog_block_types"]
            if set(finding["configuration_fields"]) & set(CONFIGURATION_FIELDS.get(block_type, ()))
        }
        block_ids = Counter(block["id"] for block in blocks)
        configuration = {
            block["id"] for block in blocks
            if block_ids[block["id"]] == 1 and block["type"] in CONFIGURATION_FIELDS and (
                block["type"] in requested_types
                or any(not block["metadata"].get(field) for field in CONFIGURATION_FIELDS[block["type"]])
            )
        }
        candidate = review_build({
            "title": workflow.title, "blocks": blocks, "findings": findings, "source_issues": source_issues,
            "configuration": configuration, "settings": {},
        })
        if candidate["summary"]["block_issues"]:
            log_output_failure(output, "workflow graph or findings failed validation")
        return candidate

    def validate_workflow_blocks(self, workflow_index):
        if not self.ready:
            raise ValueError("Validate the current specification before reviewing its blocks.")
        workflows = self.specification.workflows
        if not 0 <= workflow_index < len(workflows):
            raise ValueError("Use a workflow index from the latest validation result.")
        workflow = workflows[workflow_index]
        key = self.workflow_key(workflow)
        build = self.workflow_builds.get(key)
        if not build or not build["blocks"] or build["summary"]["block_issues"]:
            raise ValueError("Build a structurally valid block graph first.")
        if build.get("workflow_issues") is not None:
            return build["summary"]
        blocks = workflow_behavior_blocks(build["blocks"])
        used_types = {block["type"] for block in blocks}
        context = {
            "workflow": workflow.model_dump(),
            "requirements": self.workflow_requirements(workflow),
            "catalog": [entry for entry in BEHAVIOR_CATALOG if entry["type"] in used_types],
            "blocks": blocks,
        }
        output = self.respond(
            [{"role": "user", "content": json.dumps(context, ensure_ascii=False)}],
            WORKFLOW_VALIDATION_INSTRUCTIONS,
            text={"format": {"type": "json_schema", "name": "workflow_validation", "strict": True,
                             "schema": WorkflowValidation.model_json_schema()}},
        )
        try:
            validation = WorkflowValidation.model_validate_json(output_text(output))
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
            if check.verdict == "violated" and check.expected_behavior != check.observed_behavior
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
                self.validation = Validation.model_validate_json(output_text(output))
            except (ValidationError, KeyError, TypeError) as error:
                log_output_failure(output, "invalid specification validation output")
                raise RuntimeError("The validator returned invalid structured output.") from error
        result = {"revision": self.revision, **self.validation.model_dump()}
        if self.ready:
            pending = []
            to_validate = []
            for index, workflow in enumerate(self.specification.workflows):
                build = self.workflow_builds.get(self.workflow_key(workflow))
                item = {"workflow_index": index, "title": workflow.title}
                if build and build["blocks"] and not build["summary"]["block_issues"] and build.get("workflow_issues") is None:
                    to_validate.append(item)
                elif not build or build["summary"]["status"] != "ready":
                    pending.append(item)
            result["workflows_without_blocks"] = pending
            result["workflows_to_validate"] = to_validate
        return result


@contextmanager
def timeweb_session():
    key = os.getenv("OPENAI_API_KEY")
    if not key:
        raise RuntimeError("OPENAI_API_KEY не задан.")
    model = os.getenv("TIMEWEB_MODEL", "openai/gpt-6-luna")
    base_url = os.getenv("TIMEWEB_BASE_URL", "https://api.timeweb.ai/v1").rstrip("/")
    with httpx.Client(
        base_url=base_url + "/", headers={"Authorization": f"Bearer {key}"}, timeout=60,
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
