import json
import re
from copy import deepcopy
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
SERVICE_SETTINGS = {
    block_type: settings
    for block_type, validator in TYPE_SCHEMAS.items()
    if (settings := validator.schema.get("x-s1-copilot-service-settings"))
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
    return [
        {**block, "metadata": {
            name: value for name, value in block["metadata"].items()
            if name not in INTEGRATION_FIELDS[block["type"]]
        }}
        for block in blocks
    ]


def is_secret_setting(block_type, field):
    return TYPE_SCHEMAS[block_type].schema["properties"].get(field, {}).get("writeOnly", False)


def metadata_value(metadata, path):
    value = metadata
    for part in path:
        if not isinstance(value, dict):
            return None
        value = value.get(part)
    return value


def configuration_fields(block):
    block_type = block["type"]
    fields = {name: (name,) for name in CONFIGURATION_FIELDS.get(block_type, ())}
    validator = TYPE_SCHEMAS.get(block_type)
    if validator is not None:
        for name, paths in validator.schema.get("x-s1-copilot-form-bindings", {}).items():
            for path in paths:
                value = metadata_value(block["metadata"], path)
                if isinstance(value, str) and value:
                    fields.setdefault(name, tuple(path))
                    break
    return fields


def credential_fields(block):
    validator = TYPE_SCHEMAS.get(block["type"])
    groups = validator.schema.get("x-s1-copilot-secret-bindings", ()) if validator else ()
    fields = {}
    for group in groups:
        path = group.split(".")
        request = metadata_value(block["metadata"], path[:-1])
        if not isinstance(request, dict) or not isinstance(headers := request.get(path[-1]), dict):
            continue
        try:
            url = urlsplit(request.get("url", ""))
            host, port = url.hostname, url.port
            if url.scheme != "https" or not host or url.username is not None or url.fragment:
                continue
        except (AttributeError, ValueError):
            continue
        authority = f"[{host}]" if ":" in host else host
        origin = f"https://{authority}" + (f":{port}" if port is not None and port != 443 else "")
        fields.update({
            f"credential:{name}": (origin, name)
            for binding in headers.values()
            if isinstance(binding, dict) and isinstance(name := binding.get("$secret"), str)
            and re.fullmatch(r"[a-z][a-z0-9_-]{0,63}", name)
        })
    return fields


def configured_field(block, field, path, saved):
    return field in saved or (
        not is_secret_setting(block["type"], field)
        and bool(metadata_value(block["metadata"], path))
    )


def configuration_form(build, allow_secrets, has_service=False):
    sections = []
    for block in build["blocks"]:
        block_id, block_type = block["id"], block["type"]
        if block_id not in build["configuration"]:
            continue
        entered = build["settings"].get(block_id, {})
        fields = []
        for field, path in configuration_fields(block).items():
            secret = is_secret_setting(block_type, field)
            fields.append({
                "name": field,
                "secret": secret,
                "editable": allow_secrets or not secret,
                "confirmed": configured_field(block, field, path, entered),
                "value": None if secret else metadata_value(block["metadata"], path),
            })
        for field, (origin, name) in credential_fields(block).items():
            fields.append({
                "name": field, "secret": True, "editable": has_service,
                "confirmed": (origin, name) in build.get("http_credentials", ()),
                "value": None, "origin": origin,
            })
        sections.append({"block_id": block_id, "block_type": block_type, "fields": fields})
    return sections


def validate_settings(block, values, allow_secrets):
    settings, errors = {}, {}
    block_type = block["type"]
    allowed = configuration_fields(block)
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
        schema = TYPE_SCHEMAS[block_type].schema["properties"].get(field, {}) if allowed[field] == (field,) else {}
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
    blocks = []
    review_needed = False
    for block in build["blocks"]:
        if block["id"] == block_id:
            paths = configuration_fields(block)
            metadata = deepcopy(block["metadata"])
            for name, value in settings.items():
                if isinstance(value, SecretStr):
                    continue
                target = metadata
                for part in paths[name][:-1]:
                    target = target[part]
                leaf = paths[name][-1]
                if len(paths[name]) > 1 and target[leaf] != value:
                    review_needed = True
                target[leaf] = value
            block = {**block, "metadata": metadata}
        blocks.append(block)
    updated = {**build, "blocks": blocks, "settings": {**build["settings"], block_id: entered}}
    if review_needed:
        updated.pop("workflow_issues", None)
    return review_build(updated)


def review_build(build):
    blocks = build["blocks"]
    pending = {}
    validation_blocks = []
    for block in blocks:
        block_id, block_type = block["id"], block["type"]
        settings = build["settings"].get(block_id, {})
        if block_id in build["configuration"]:
            remaining = sum(
                not configured_field(block, field, path, settings)
                for field, path in configuration_fields(block).items()
            )
            remaining += sum(ref not in build.get("http_credentials", ()) for ref in credential_fields(block).values())
            if remaining:
                pending[block_id] = (block_type, remaining)
        # The validator only needs to know a write-only string was provided.
        # Never insert a credential into a graph or a validation error.
        presence = {name: "configured" for name, value in settings.items() if isinstance(value, SecretStr)}
        validation_blocks.append({**block, "metadata": {**block["metadata"], **presence}})

    findings = []
    for finding in build["findings"]:
        if finding["kind"] != "integration_configuration":
            findings.append(finding)
            continue
        required_fields = [
            configured_field(block, field, path, build["settings"].get(block["id"], {}))
            for block in blocks if block["type"] in finding["catalog_block_types"]
            for field, path in configuration_fields(block).items()
            if field in finding["configuration_fields"]
        ]
        if not required_fields or not all(required_fields):
            findings.append(finding)

    issues = list(build["source_issues"])
    if blocks:
        issues.extend(block_issues(validation_blocks, {kind for kind, _ in pending.values()}))
    elif not issues and not findings:
        issues.append("The builder returned neither blocks nor an explanation.")
    workflow_issues = build.get("workflow_issues")
    needs_rebuild = build.get("needs_rebuild", False)
    expression_check_pending = build.get("expression_check_pending", False)
    blocking_findings = [finding for finding in findings if finding["kind"] != "api_documentation"]
    status = "ready"
    if needs_rebuild or expression_check_pending or issues or blocking_findings or pending or workflow_issues is None:
        status = "draft" if blocks else "blocked"
    summary = {
        "workflow": build["title"],
        "status": status,
        "block_count": len(blocks),
        "findings": findings,
        "block_issues": issues,
        "workflow_issues": workflow_issues,
        "configuration_pending": sum(remaining for _, remaining in pending.values()),
    }
    if expression_check_pending:
        summary["expression_check_pending"] = True
    if needs_rebuild:
        summary["needs_rebuild"] = True
        if build.get("rebuild_issues"):
            summary["rebuild_issues"] = build["rebuild_issues"]
    sources = dict.fromkeys(source["url"] for result in build.get("api_research", []) for source in result["sources"])
    if sources:
        summary["api_sources"] = list(sources)
    return {**build, "summary": summary}


class GeneratedBlock(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    type: str
    metadata_json: str


class BuildFinding(BaseModel):
    model_config = ConfigDict(extra="forbid")

    kind: Literal["owner_decision", "integration_configuration", "missing_capability", "api_documentation"]
    requirement_id: str
    message: str
    catalog_block_types: list[str]
    missing_block_type: str | None
    configuration_fields: list[str]


def _escape_inner_quotes(text):
    out = []
    containers = []
    in_string = False
    is_key = False
    escaped = False
    length = len(text)
    for i, ch in enumerate(text):
        if not in_string:
            if ch in "{[":
                containers.append(ch)
            elif ch in "}]" and containers:
                containers.pop()
            elif ch == '"':
                in_string = True
                j = len(out) - 1
                while j >= 0 and out[j] in " \t\r\n":
                    j -= 1
                is_key = bool(containers and containers[-1] == "{" and j >= 0 and out[j] in "{,")
            out.append(ch)
            continue
        if escaped:
            out.append(ch)
            escaped = False
            continue
        if ch == "\\":
            out.append(ch)
            escaped = True
            continue
        if ch == '"':
            k = i + 1
            while k < length and text[k] in " \t\r\n":
                k += 1
            nxt = text[k] if k < length else ""
            valid_close = (nxt == ":") if is_key else (nxt in ",}]" or nxt == "")
            if valid_close:
                in_string = False
                is_key = False
                out.append(ch)
            else:
                out.append('\\"')
            continue
        out.append(ch)
    return "".join(out)


def _repair_json_object(raw):
    text = raw.strip()
    if text.startswith("```"):
        text = re.sub(r"^```(?:json)?\s*|\s*```$", "", text, flags=re.IGNORECASE).strip()
    repaired = re.sub(r",\s*([}\]])", r"\1", text)
    try:
        return json.loads(repaired, strict=False)
    except ValueError:
        return json.loads(_escape_inner_quotes(repaired), strict=False)


class BuildResult(BaseModel):
    model_config = ConfigDict(extra="forbid")

    blocks: list[GeneratedBlock]
    findings: list[BuildFinding]

    def decode_blocks(self):
        blocks, issues = [], []
        for item in self.blocks:
            try:
                metadata = json.loads(item.metadata_json, strict=False)
            except ValueError as error:
                try:
                    metadata = _repair_json_object(item.metadata_json)
                except ValueError:
                    issues.append(f"{item.id}: metadata_json must contain a JSON object ({error}).")
                    continue
            if not isinstance(metadata, dict):
                issues.append(f"{item.id}: metadata_json must contain a JSON object.")
                continue
            for field in INTEGRATION_FIELDS.get(item.type, ()):
                value = metadata.get(field)
                if is_secret_setting(item.type, field) or value is None or (
                    isinstance(value, str) and not value.strip()
                ):
                    metadata.pop(field, None)
            blocks.append({"id": item.id, "type": item.type, "metadata": metadata})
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
            values = [
                item
                for value in values
                if isinstance(value, (list, dict))
                for item in (value.values() if isinstance(value, dict) else value)
            ]
        else:
            values = [value[part] for value in values if isinstance(value, dict) and part in value]
    return (value for value in values if isinstance(value, str))


def _iter_expressions(value, parent_key=None):
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "$cel" and isinstance(item, str):
                yield item
            elif key in ("expr", "expression", "condition", "when", "expect") and isinstance(item, str):
                yield item
            elif key == "text" and isinstance(item, str):
                for expr in re.findall(r"\{\{(.*?)\}\}", item, flags=re.DOTALL):
                    yield expr
            else:
                yield from _iter_expressions(item, key)
    elif isinstance(value, list):
        for item in value:
            yield from _iter_expressions(item, parent_key)


def _iter_refs(value):
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "ref" and isinstance(item, str):
                yield item
            else:
                yield from _iter_refs(item)
    elif isinstance(value, list):
        for item in value:
            yield from _iter_refs(item)


def _static_lint_issues(by_id, links):
    issues = []
    known_roots = {"input", "state", "dialog", "config", "event", "context"}
    http_ids = {bid for bid, b in by_id.items() if b["type"] in ("http", "poll_http")}
    responses_http_ids = {
        bid for bid in http_ids
        if "/v1/responses" in str(
            by_id[bid]["metadata"].get("url")
            or (by_id[bid]["metadata"].get("request") or {}).get("url")
            or ""
        )
    }
    exposed_config = set()
    for block in by_id.values():
        exposed_config.update(configuration_fields(block).keys())
        for name in credential_fields(block):
            exposed_config.add(name.removeprefix("credential:"))

    direct_success_from_http = {}
    for bid in http_ids:
        on_map = by_id[bid]["metadata"].get("on")
        if isinstance(on_map, dict) and isinstance(on_map.get("success"), str):
            direct_success_from_http.setdefault(on_map["success"], set()).add(bid)

    for block_id, block in by_id.items():
        metadata = block["metadata"]
        for ref in _iter_refs(metadata):
            if ref.startswith("steps."):
                fixed = ref.removeprefix("steps.")
                issues.append(f"{block_id}: ref {ref!r} must not start with 'steps.' (use {fixed!r}).")
                continue
            head = ref.split(".", 1)[0]
            if head and head not in known_roots and head not in by_id:
                issues.append(f"{block_id}: ref {ref!r} refers to unknown block {head!r}.")

        exprs = list(_iter_expressions(metadata))
        if block["type"] == "set":
            if isinstance(metadata.get("value"), str):
                exprs.append(metadata["value"])
            for item in metadata.get("assign") or []:
                if isinstance(item, dict) and isinstance(item.get("value"), str):
                    exprs.append(item["value"])

        for expr in exprs:
            for step_id in re.findall(r"\bsteps\.([A-Za-z_][A-Za-z0-9_-]*)\b", expr):
                if step_id not in by_id:
                    issues.append(f"{block_id}: expression references unknown block 'steps.{step_id}'.")
            for cfg_key in re.findall(r"\bconfig\.([A-Za-z_][A-Za-z0-9_-]*)\b", expr):
                if cfg_key not in exposed_config:
                    issues.append(
                        f"{block_id}: references 'config.{cfg_key}', which is not exposed in any block configuration field."
                    )
            for resp_id in responses_http_ids:
                if f"steps.{resp_id}.result.body.output_text" in expr:
                    issues.append(
                        f"{block_id}: raw HTTP /v1/responses block {resp_id!r} has no 'body.output_text' field; "
                        "extract text from 'body.output' or use '/v1/chat/completions'."
                    )

        if block_id in direct_success_from_http and block["type"] in ("set", "send_message"):
            for http_id in sorted(direct_success_from_http[block_id]):
                if any(re.search(rf"\bsteps\.{re.escape(http_id)}\.result\.body\b.*\[0\]", e) for e in exprs):
                    issues.append(
                        f"{block_id}: indexes into 'steps.{http_id}.result.body' directly on HTTP success without a "
                        "guarding condition checking non-null body and non-empty array."
                    )

        if block["type"] == "condition":
            expr_text = " ".join(exprs)
            slash_cmds = set(re.findall(r"""==\s*['"](/[a-z][a-z0-9_]*)['"]""", expr_text))
            if len(slash_cmds) == 1 and re.search(r"\bsteps\.[A-Za-z_][A-Za-z0-9_-]*\.result\.text\b", expr_text):
                cmd = next(iter(slash_cmds))
                issues.append(
                    f"{block_id}: manually matches single command {cmd!r} against wait_message text; "
                    "use a native command block (scope: 'run' or separate entry workflow) instead."
                )

    return issues


def block_issues(blocks, unconfigured_types=()):
    issues = []
    for block in blocks:
        validator = TYPE_SCHEMAS.get(block["type"])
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
        routing = TYPE_SCHEMAS[kind].schema.get("x-s1-routing", {})
        if (entry := routing.get("entry")) and metadata.get(entry["field"]) == entry["value"]:
            entries.append(block_id)
        if (field := routing.get("commandField")) and (name := metadata.get(field)):
            commands.setdefault(name, set()).add(block_id)

    if len(entries) != 1:
        issues.append("The selected workflow needs exactly one explicit entry block.")
    links = {}
    for block_id, block in by_id.items():
        metadata = block["metadata"]
        routing = TYPE_SCHEMAS[block["type"]].schema.get("x-s1-routing", {})
        targets = {
            value
            for path in GRAPH_ROUTING["targetPaths"] + routing.get("targetPaths", [])
            for value in _metadata_strings(metadata, path)
        }
        for path in GRAPH_ROUTING["commandTargetPaths"] + routing.get("commandTargetPaths", []):
            for command in _metadata_strings(metadata, path):
                if command in commands:
                    targets.update(commands[command])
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
    unreachable = [f"{block_id}: block is unreachable from the entry." for block_id in sorted(by_id.keys() - visited)]
    if unreachable:
        return unreachable
    return _static_lint_issues(by_id, links)
