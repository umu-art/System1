import json
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator
from pydantic import BaseModel, ConfigDict


SCHEMA_FILE = Path(__file__).with_name("workflow-blocks.schema.yaml")
if not SCHEMA_FILE.is_file():
    SCHEMA_FILE = Path(__file__).resolve().parents[3] / "api/src/workflow-blocks.schema.yaml"
SCHEMA = yaml.safe_load(SCHEMA_FILE.read_text(encoding="utf-8"))["components"]
CATALOG = [
    {**entry, "schema": json.loads(entry["schema"])}
    for entry in SCHEMA["examples"]["workflow-block-catalog-example"]["value"]["blockTypes"]
]
BLOCK_SCHEMA = Draft202012Validator(SCHEMA["schemas"]["WorkflowBlockDto"])
TYPE_SCHEMAS = {
    entry["type"]: Draft202012Validator(
        entry["schema"], format_checker=Draft202012Validator.FORMAT_CHECKER,
    )
    for entry in CATALOG
}


class GeneratedBlock(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    type: str
    metadata_json: str


class BuildResult(BaseModel):
    model_config = ConfigDict(extra="forbid")

    blocks: list[GeneratedBlock]
    blocking_questions: list[str]
    missing_capabilities: list[str]

    def decode_blocks(self):
        blocks = []
        for item in self.blocks:
            try:
                metadata = json.loads(item.metadata_json)
            except ValueError as error:
                raise ValueError(f"{item.id}: metadata_json must contain a JSON object.") from error
            if not isinstance(metadata, dict):
                raise ValueError(f"{item.id}: metadata_json must contain a JSON object.")
            blocks.append({"id": item.id, "type": item.type, "metadata": metadata})
        return blocks


def block_issues(blocks):
    issues = []
    for block in blocks:
        validator = TYPE_SCHEMAS.get(block["type"])
        dto = {**block, "metadata": json.dumps(block["metadata"], ensure_ascii=False)}
        errors = list(BLOCK_SCHEMA.iter_errors(dto))
        if validator is None:
            issues.append(f"{block['id']}: unknown block type {block['type']!r}.")
        else:
            errors.extend(validator.iter_errors(block["metadata"]))
        issues.extend(f"{block['id']} {error.json_path}: {error.message}" for error in errors)
    if issues:
        return issues

    entries = []
    commands = {}
    by_id = {}
    for block in blocks:
        block_id, kind, metadata = block["id"], block["type"], block["metadata"]
        if block_id in by_id:
            issues.append(f"Duplicate block ID {block_id!r}.")
        by_id[block_id] = block
        if kind == "command":
            name = metadata["command"]
            if name in commands:
                issues.append(f"Duplicate command {name!r}.")
            commands[name] = block_id
            if metadata["scope"] == "entry":
                entries.append(block_id)

    if len(entries) > 1:
        issues.append("The selected workflow must have only one entry command.")
    if not entries:
        entries = [block["id"] for block in blocks if block["type"] == "wait_message"]
        if not entries:
            issues.append("The selected workflow needs an entry command or wait_message.")
    links = {}
    for block_id, block in by_id.items():
        metadata = block["metadata"]
        targets = {metadata[key] for key in ("next", "default", "onError", "onSucceeded", "onCanceled") if key in metadata}
        targets.update(case["next"] for case in metadata.get("cases", []))
        for button in metadata.get("buttons", []):
            if "command" in button:
                command = button["command"]
                if command not in commands:
                    issues.append(f"{block_id}: button refers to unknown command {command!r}.")
                else:
                    targets.add(commands[command])
        issues.extend(f"{block_id}: transition refers to unknown block {target!r}." for target in sorted(targets - by_id.keys()))
        links[block_id] = targets
    if issues:
        return issues

    unvisited = set(by_id)
    for entry in entries:
        visited = set()
        pending = [entry]
        while pending:
            block_id = pending.pop()
            if block_id not in visited:
                visited.add(block_id)
                pending.extend(links[block_id] - visited)
        if len(by_id) - len(visited) < len(unvisited):
            unvisited = by_id.keys() - visited
        if not unvisited:
            break
    return [f"{block_id}: block is unreachable from the entry." for block_id in sorted(unvisited)]
