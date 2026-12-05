from copy import deepcopy

from components import children, instance

import json
from pathlib import Path
from typing import Literal
from urllib.parse import urlsplit

import yaml
from jsonschema import Draft202012Validator
from pydantic import BaseModel, ConfigDict, SecretStr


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


CONFIGURATION_FIELDS = {
    block_type: tuple(fields)
    for block_type, validator in TYPE_SCHEMAS.items()
    if (fields := validator.schema.get("x-s1-copilot-form-fields"))
}
GRAPH_ROUTING = BLOCK_SCHEMA.schema["x-s1-routing"]


INTEGRATION_FIELDS = {
    block_type: set(CONFIGURATION_FIELDS.get(block_type, ())) | {
        name for name, schema in validator.schema.get("properties", {}).items() if schema.get("writeOnly")
    }
    for block_type, validator in TYPE_SCHEMAS.items()
}


def _behavior_descriptor(entry):
    hidden = INTEGRATION_FIELDS[entry["type"]]
    if not hidden:
        return entry
    schema = {key: value for key, value in entry["schema"].items() if key not in ("examples", "x-s1-copilot-form-fields")}
    schema["properties"] = {
        name: definition for name, definition in schema["properties"].items() if name not in hidden
    }
    schema["required"] = [name for name in schema.get("required", ()) if name not in hidden]
    return {**entry, "schema": schema}


BEHAVIOR_CATALOG = [_behavior_descriptor(entry) for entry in CATALOG]


def workflow_behavior_blocks(blocks):
    visible = []
    for block in blocks:
        meta = {k: v for k, v in block["metadata"].items() if k not in INTEGRATION_FIELDS.get(block["type"], ())}
        if instance(block):
            d = meta["definition"]
            meta["definition"] = {**d, "blocks": workflow_behavior_blocks(d["blocks"])}
        visible.append({**block, "metadata": meta})
    return visible


def is_secret_setting(block_type, field):
    return TYPE_SCHEMAS[block_type].schema["properties"][field].get("writeOnly", False)


def configuration_form(build, allow_secrets):
    sections = []
    for block in build["blocks"]:
        block_id, block_type = block["id"], block["type"]
        if block_id not in build["configuration"]:
            continue
        entered = build["settings"].get(block_id, {})
        fields = []
        for field in CONFIGURATION_FIELDS[block_type]:
            secret = is_secret_setting(block_type, field)
            fields.append({
                "name": field,
                "secret": secret,
                "editable": allow_secrets or not secret,
                "confirmed": field in entered,
                "value": None if secret else block["metadata"].get(field, ""),
            })
        sections.append({"block_id": block_id, "block_type": block_type, "fields": fields})
    return sections


def validate_settings(block_type, values, allow_secrets):
    settings, errors = {}, {}
    allowed = CONFIGURATION_FIELDS.get(block_type, ())
    for field, value in values.items():
        if field not in allowed:
            errors[field] = "Это поле нельзя менять через настройки интеграции."
            continue
        secret = is_secret_setting(block_type, field)
        value = value.strip()
        if not value:
            continue
        if secret and not allow_secrets:
            errors[field] = "Ключ можно ввести в локальном чате."
            continue
        schema = TYPE_SCHEMAS[block_type].schema["properties"][field]
        if len(value) > 2048 or not TYPE_SCHEMAS[block_type].evolve(schema=schema).is_valid(value):
            errors[field] = "Проверьте формат значения."
            continue
        if schema.get("x-s1-copilot-http-url"):
            try:
                url = urlsplit(value)
                valid = url.scheme in ("http", "https") and bool(url.hostname)
            except ValueError:
                valid = False
            if not valid:
                errors[field] = "Введите полный URL с http:// или https://."
                continue
        settings[field] = SecretStr(value) if secret else value
    return settings, errors


def update_build_settings(build, block_id, settings):
    entered = {**build["settings"].get(block_id, {}), **settings}
    public = {name: value for name, value in settings.items() if not isinstance(value, SecretStr)}
    blocks = [
        {**block, "metadata": {**block["metadata"], **public}} if block["id"] == block_id else block
        for block in build["blocks"]
    ]
    return review_build({**build, "blocks": blocks, "settings": {**build["settings"], block_id: entered}})


def review_build(build):
    blocks = build["blocks"]
    pending = {}
    validation_blocks = []
    for block in blocks:
        block_id, block_type = block["id"], block["type"]
        settings = build["settings"].get(block_id, {})
        if block_id in build["configuration"]:
            remaining = len(set(CONFIGURATION_FIELDS[block_type]) - settings.keys())
            if remaining:
                pending[block_id] = (block_type, remaining)
        # The validator only needs to know a write-only string was provided.
        # Never insert a credential into a graph or a validation error.
        presence = {name: "configured" for name, value in settings.items() if isinstance(value, SecretStr)}
        validation_blocks.append({**block, "metadata": {**block["metadata"], **presence}})

    findings = []
    for finding in build["findings"]:
        settings_needed = {
            (block["id"], field)
            for block in blocks if block["type"] in finding["catalog_block_types"]
            for field in finding["configuration_fields"] if field in CONFIGURATION_FIELDS.get(block["type"], ())
        }
        if finding["kind"] != "integration_configuration" or not settings_needed or any(
            field not in build["settings"].get(block_id, {}) for block_id, field in settings_needed
        ):
            findings.append(finding)

    issues = list(build["source_issues"])
    if blocks:
        issues.extend(block_issues(validation_blocks, {kind for kind, _ in pending.values()}))
    elif not issues and not findings:
        issues.append("The builder returned neither blocks nor an explanation.")
    workflow_issues = build.get("workflow_issues")
    status = "ready"
    if issues or findings or pending or workflow_issues is None or workflow_issues:
        status = "draft" if blocks else "blocked"
    return {**build, "summary": {
        "workflow": build["title"],
        "status": status,
        "block_count": len(blocks),
        "findings": findings,
        "block_issues": issues,
        "workflow_issues": workflow_issues,
        "configuration_pending": sum(remaining for _, remaining in pending.values()),
    }}


def hydrate_definition(kind, metadata, library, depth=0):
    if depth >= 16:
        return
    if kind not in TYPE_SCHEMAS and "definition" not in metadata and isinstance(metadata.get("version"), int):
        saved = library.get((kind, metadata["version"]))
        if saved:
            metadata.pop("version")
            metadata["definition"] = deepcopy(saved)
    definition = metadata.get("definition")
    if isinstance(definition, dict) and isinstance(definition.get("blocks"), list):
        for child in definition["blocks"]:
            if isinstance(child, dict) and isinstance(child.get("metadata"), dict) and isinstance(child.get("type"), str):
                hydrate_definition(child["type"], child["metadata"], library, depth + 1)


def sanitize_component(block, depth=0):
    if depth >= 16 or not TYPE_SCHEMAS["component"].is_valid(block["metadata"]):
        raise ValueError("Invalid component definition")
    definition = block["metadata"]["definition"]
    by_id = {child["id"]: child for child in definition["blocks"]}
    for setting in definition.get("settings", {}).values():
        child = by_id.get(setting["block"])
        field = setting["field"].split("/")[1]
        if child is None or field in INTEGRATION_FIELDS.get(child["type"], ()) or field == "definition":
            raise ValueError("Invalid exposed configuration field")
    for child in definition["blocks"]:
        for field in INTEGRATION_FIELDS.get(child["type"], ()):
            if is_secret_setting(child["type"], field):
                child["metadata"].pop(field, None)
        if instance(child):
            sanitize_component(child, depth + 1)


class GeneratedBlock(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    type: str
    metadata_json: str


class BuildFinding(BaseModel):
    model_config = ConfigDict(extra="forbid")

    kind: Literal["owner_decision", "integration_configuration", "missing_capability"]
    requirement_id: str
    message: str
    catalog_block_types: list[str]
    missing_block_type: str | None
    configuration_fields: list[str]


class BuildResult(BaseModel):
    model_config = ConfigDict(extra="forbid")

    blocks: list[GeneratedBlock]
    findings: list[BuildFinding]

    def decode_blocks(self, definitions=()):
        library = {(d["name"], d["version"]): d for d in definitions}
        blocks, issues = [], []
        for item in self.blocks:
            try:
                metadata = json.loads(item.metadata_json)
            except ValueError:
                metadata = None
            if not isinstance(metadata, dict):
                issues.append(f"{item.id}: metadata_json must contain a JSON object.")
                continue
            hydrate_definition(item.type, metadata, library)
            for field in INTEGRATION_FIELDS.get(item.type, ()):
                value = metadata.get(field)
                if is_secret_setting(item.type, field) or value is None or (
                    isinstance(value, str) and not value.strip()
                ):
                    metadata.pop(field, None)
            block = {"id": item.id, "type": item.type, "metadata": metadata}
            if instance(block):
                try:
                    sanitize_component(block)
                except ValueError as error:
                    issues.append(f"{item.id}: {error}")
                    continue
            blocks.append(block)
        return blocks, issues

    def check_findings(self, requirement_ids):
        findings, issues = [], []
        for finding in self.findings:
            label = finding.requirement_id
            unknown = set(finding.catalog_block_types) - TYPE_SCHEMAS.keys()
            if label not in requirement_ids:
                issues.append(f"Builder finding refers to an unknown workflow requirement {label!r}.")
            elif unknown:
                issues.append(f"{label}: builder finding cites unknown catalog types: {', '.join(sorted(unknown))}.")
            elif finding.kind == "missing_capability" and finding.missing_block_type in TYPE_SCHEMAS:
                issues.append(f"{label}: the catalog already contains {finding.missing_block_type!r}. Check its configuration or how it is used.")
            elif finding.kind == "integration_configuration" and not finding.catalog_block_types:
                issues.append(f"{label}: name the catalog block that requires configuration.")
            else:
                available_fields = {
                    field for block_type in finding.catalog_block_types
                    for field in CONFIGURATION_FIELDS.get(block_type, ())
                } if finding.kind == "integration_configuration" else set()
                if set(finding.configuration_fields) - available_fields:
                    issues.append(f"{label}: configuration_fields must name form fields for the cited integration blocks.")
                else:
                    findings.append(finding.model_dump())
        return findings, issues


def _metadata_strings(metadata, path):
    values = [metadata]
    for part in path.split("."):
        if part == "*":
            values = [item for value in values if isinstance(value, list) for item in value]
        else:
            values = [value[part] for value in values if isinstance(value, dict) and part in value]
    return (value for value in values if isinstance(value, str))


def block_issues(blocks, unconfigured_types=(), *, entry_id=None, ports=(), depth=0):
    if depth > 16:
        return ["Component nesting limit exceeded."]
    issues = []
    for block in blocks:
        kind = "component" if instance(block) else block["type"]
        validator = TYPE_SCHEMAS.get(kind)
        dto = {**block, "metadata": json.dumps(block["metadata"], ensure_ascii=False)}
        errors = list(BLOCK_SCHEMA.iter_errors(dto))
        if validator is None:
            issues.append(f"{block['id']}: unknown block type {block['type']!r}.")
        else:
            expected = set()
            if block["type"] in unconfigured_types:
                expected = {
                    f"{field!r} is a required property"
                    for field in CONFIGURATION_FIELDS.get(block["type"], ())
                }
            errors.extend(
                error for error in validator.iter_errors(block["metadata"])
                if not (error.validator == "required" and not error.path and error.message in expected)
            )
        issues.extend(f"{block['id']} {error.json_path}: {error.message}" for error in errors)
        if depth and not errors:
            meta = block["metadata"]
            if meta.get("resetAfterReceive") is False:
                issues.append(f"{block['id']}: a component wait must finish on receipt")
            if kind == "component" and set(meta["definition"]["ports"]) - meta["on"].keys():
                issues.append(f"{block['id']}: connect each nested port to a block or return port")
            elif kind not in ("component", "condition", "wait_payment", "handoff_support") and not meta.get("next"):
                issues.append(f"{block['id']}: missing internal next or return port")
        if kind == "component" and not errors:
            meta = block["metadata"]
            d = meta["definition"]
            if set(meta["on"]) - set(d["ports"]) or meta.get("args", {}).keys() != d.get("inputs", {}).keys():
                issues.append(f"{block['id']}: component arguments or ports do not match its interface")
            try:
                inner = children(block)
                issues.extend(f"{block['id']}/{issue}" for issue in block_issues(
                    inner, entry_id=d["entry"], ports=d["ports"], depth=depth + 1))
            except ValueError as error:
                issues.append(f"{block['id']}: {error}")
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
        routing = TYPE_SCHEMAS["component" if instance(block) else kind].schema.get("x-s1-routing", {})
        if (entry := routing.get("entry")) and metadata.get(entry["field"]) == entry["value"]:
            entries.append(block_id)
        if (field := routing.get("commandField")) and (name := metadata.get(field)):
            if name in commands:
                issues.append(f"Duplicate command {name!r}.")
            commands[name] = block_id

    if entry_id is not None:
        if entries:
            issues.append("An inner component cannot have an external entry")
        entries = [entry_id]
    if len(entries) != 1:
        issues.append("The selected workflow needs exactly one explicit entry block.")
    links = {}
    for block_id, block in by_id.items():
        metadata = block["metadata"]
        routing = TYPE_SCHEMAS["component" if instance(block) else block["type"]].schema.get("x-s1-routing", {})
        targets = {
            value
            for path in GRAPH_ROUTING["targetPaths"] + routing.get("targetPaths", [])
            for value in _metadata_strings(metadata, path)
        }
        if instance(block):
            targets.update(metadata["on"].values())
        targets -= {"@" + port for port in ports}
        for path in GRAPH_ROUTING["commandTargetPaths"] + routing.get("commandTargetPaths", []):
            for command in _metadata_strings(metadata, path):
                if command not in commands:
                    issues.append(f"{block_id}: button refers to unknown command {command!r}.")
                else:
                    targets.add(commands[command])
        issues.extend(f"{block_id}: transition refers to unknown block {target!r}." for target in sorted(targets - by_id.keys()))
        links[block_id] = targets
    if issues:
        return issues

    visited = set()
    pending = entries.copy()
    while pending:
        block_id = pending.pop()
        if block_id not in visited:
            visited.add(block_id)
            pending.extend(links[block_id] - visited)
    return [f"{block_id}: block is unreachable from the entry." for block_id in sorted(by_id.keys() - visited)]
