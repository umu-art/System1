"""Static review of the service produced by Copilot, independent of execution."""
from collections import Counter
from functools import lru_cache
import json
from pathlib import Path
import re
from statistics import median

from dataset import CONTINUATIONS


PRODUCT_VERSION = 3
MESSAGE_QUALITY = "message_quality"
MESSAGE_VERDICTS = ("0", "1", "2", "unknown")
CRAFT_CHECKS = ("memory", "promises", "privacy")
PATH_CHECKS = ("graceful_degradation_rate", "end_user_ux_pass", "runtime_realism_rate")
CHECKS = ("full_scope_rate", *CRAFT_CHECKS, *PATH_CHECKS)
OPTIONAL = {"memory", "privacy", "graceful_degradation_rate"}
ACTIONS = ("fact", "choice", "default", "compromise", "retry", "technical")
CATALOG = Path(__file__).resolve().parent.joinpath("../../../../api/src/workflow-blocks.schema.yaml").resolve()


def statuses(key):
    if key == MESSAGE_QUALITY:
        return list(MESSAGE_VERDICTS)
    return ["pass", "fail", "unknown"] + (["na"] if key in OPTIONAL else [])


@lru_cache(maxsize=1)
def block_descriptions():
    if not CATALOG.is_file():
        return {}
    # Use the repository catalogue without adding a YAML dependency to the standalone runner.
    chunks = re.split(r"(?m)^[ \t]*- type: ([\w.-]+)[ \t]*$", CATALOG.read_text(encoding="utf-8"))
    return {name: desc.partition("schema:")[0].partition("description:")[2].strip(" >-\n|")
            for name, desc in zip(chunks[1::2], chunks[2::2])}


def form_fields(state):
    for workflow in state.get("workflow_configuration") or []:
        for block in (workflow or {}).get("blocks") or []:
            for field in block.get("fields") or []:
                yield block.get("block_id"), field


def product_evidence(state):
    kinds = {b["type"] for graph in state.get("workflow_blocks") or [] for b in graph or []}
    return {
        "contracts": {k: v for k, v in block_descriptions().items() if k in kinds},
        "configuration_fields": [{"block": block_id, "name": f.get("name"), "secret": f.get("secret"),
                                  "confirmed": f.get("confirmed")} for block_id, f in form_fields(state)],
        "service_settings": [k for k in state.get("service_settings") or [] if isinstance(k, str)],
    }


def validate_review(review, candidates):
    expected_keys = {*CHECKS, MESSAGE_QUALITY, "owner_actions", "external_steps"}
    if not isinstance(review, dict) or set(review) != expected_keys:
        raise ValueError("Incomplete product review")
    for key in (*CHECKS, MESSAGE_QUALITY):
        item = review[key]
        if (not isinstance(item, dict) or item.get("verdict") not in statuses(key)
                or not isinstance(item.get("reason"), str) or not item["reason"].strip()):
            raise ValueError(f"Invalid product verdict for {key}")
    actions = review["owner_actions"]
    if (not isinstance(actions, list) or any(not isinstance(a, dict) or type(a.get("id")) is not int
                                             or a.get("kind") not in ACTIONS for a in actions)
            or sorted(a["id"] for a in actions) != sorted(q["id"] for q in candidates)):
        raise ValueError("Owner actions must cover each question exactly once")
    steps = review["external_steps"]
    if not isinstance(steps, list) or not all(isinstance(s, str) and s.strip() for s in steps):
        raise ValueError("Invalid owner setup steps")
    return {**review, "version": PRODUCT_VERSION}


def parameter_names(value):
    if isinstance(value, dict):
        for key, item in value.items():
            if key == "$secret" and isinstance(item, str):
                yield item
            elif key == "$cel" and isinstance(item, str):
                yield from re.findall(r"\bconfig\.(\w+)", item)
            else:
                yield from parameter_names(item)
    elif isinstance(value, list):
        for item in value:
            yield from parameter_names(item)


def setup_counts(state):
    if not isinstance(state.get("workflow_configuration"), list):
        return {}
    fields = [f for _, f in form_fields(state)]
    pending = [f for f in fields if f.get("confirmed") is False]
    secrets = {(f.get("origin"), f.get("name")) for f in pending if f.get("secret")}
    names = {str(f.get("name", "")).removeprefix("credential:") for f in fields}
    references = set()
    for graph in state.get("workflow_blocks") or []:
        for block in graph or []:
            metadata = block.get("metadata")
            if isinstance(metadata, str):
                try:
                    metadata = json.loads(metadata)
                except ValueError:
                    continue
            references.update(parameter_names(metadata))
    return {
        "pending_fields": len(pending), "pending_nonsecret": sum(not f.get("secret") for f in pending),
        "unique_secrets": len(secrets), "origins": len({origin for origin, _ in secrets if origin}),
        "service_settings": int(bool(state.get("service_settings"))),
        "unmatched_parameters": len(references - names),
    }


def current_review(report):
    review = report.get("product_review") or {}
    return review if report["ready"] and review.get("version") in (1, 2, PRODUCT_VERSION) else {}


def owner_effort(report):
    state = report.get("snapshot") or {}
    review = current_review(report)
    users = [m.get("content") for m in state.get("dialog") or [] if m.get("role") == "user"]
    effort = {
        "extra_turns": max((report.get("owner_turns") or len(users)) - 1, 0),
        "reminders": sum(text in CONTINUATIONS.values() for text in users[1:]),
    }
    if report["ready"]:
        effort.update(setup_counts(state))
    assessments = (report.get("metrics") or {}).get("question_assessments")
    if isinstance(assessments, list):
        effort["questions"] = len(assessments)
        effort["unnecessary"] = sum(q.get("acceptable") is False for q in assessments)
    if review:
        actions = Counter(action["kind"] for action in review["owner_actions"])
        effort.update({kind: actions[kind] for kind in ACTIONS})
        effort["external_steps"] = len(review["external_steps"])
    return effort


def product_row(report):
    review = current_review(report)
    values = {k: review[k]["verdict"] if k in review else None for k in CHECKS}
    mq = review.get(MESSAGE_QUALITY)
    values[MESSAGE_QUALITY] = mq["verdict"] if isinstance(mq, dict) and mq.get("verdict") in MESSAGE_VERDICTS else None
    if not report["ready"]:
        values["full_scope_rate"] = "fail"
    values["product_craft"] = {key: values[key] for key in CRAFT_CHECKS}
    values["owner_launch_friction"] = owner_effort(report)
    values["product_error"] = report.get("product_regrade_error") or report.get("product_error")
    return values


def message_quality_counts(values):
    counts = Counter(values)
    scores = [int(v) for v in values if v in ("0", "1", "2")]
    evaluated = len(scores)
    adequate = counts["1"] + counts["2"]
    return {
        "average": round(sum(scores) / evaluated, 2) if evaluated else None,
        "adequate": adequate,
        "evaluated": evaluated,
        "adequate_rate": round(100 * adequate / evaluated, 2) if evaluated else None,
        "counts": {"0": counts["0"], "1": counts["1"], "2": counts["2"]},
        "unknown": counts["unknown"],
        "missing": counts[None],
    }


def verdict_counts(values):
    counts = Counter(values)
    evaluated = counts["pass"] + counts["fail"]
    return {"passed": counts["pass"], "evaluated": evaluated,
            "rate": round(100 * counts["pass"] / evaluated, 2) if evaluated else None,
            "not_applicable": counts["na"], "unknown": counts["unknown"], "missing": counts[None]}


def confirmed_fraction(rows, key):
    counts = verdict_counts(row[key] for row in rows)
    # Keep uncertain judgments in the original cohort.
    counts["total"] = len(rows)
    counts["rate"] = (round(100 * counts["passed"] / len(rows), 2)
                      if rows and not counts["missing"] else None)
    return counts


def summarize_effort(rows):
    totals = Counter()
    for row in rows:
        totals.update(row)
    secrets = [row["unique_secrets"] for row in rows if "unique_secrets" in row]
    return {
        "services": len(rows), "totals": dict(totals),
        "configuration_observed": len(secrets),
        "median_secrets": median(secrets) if secrets else None,
        "multiple_secrets": sum(n >= 2 for n in secrets),
        "incomplete_forms": sum(row.get("unmatched_parameters", 0) > 0 for row in rows),
        "actions_observed": sum("external_steps" in row for row in rows),
        "technical_help_services": sum(row.get("technical", 0) > 0 for row in rows),
        "services_with_external_steps": sum(row.get("external_steps", 0) > 0 for row in rows),
        "questions_observed": sum("questions" in row for row in rows),
    }


def summarize_product(reports):
    rows = [product_row(r) for r in reports]
    ready = [row for row, report in zip(rows, reports) if report["ready"]]
    craft = {key: verdict_counts(row[key] for row in ready) for key in CRAFT_CHECKS}
    return {
        "product_reviewed": sum(bool(current_review(r)) for r in reports if r["ready"]),
        "full_scope_rate": confirmed_fraction(rows, "full_scope_rate"),
        "scope_among_ready": confirmed_fraction(ready, "full_scope_rate"),
        "message_quality": message_quality_counts([row[MESSAGE_QUALITY] for row in ready]),
        "owner_launch_friction": summarize_effort([row["owner_launch_friction"] for row in ready]),
        "extra_owner_turns_all": sum(row["owner_launch_friction"]["extra_turns"] for row in rows),
        "reminders_all": sum(row["owner_launch_friction"]["reminders"] for row in rows),
        "product_craft": craft,
        **{key: verdict_counts(row[key] for row in ready) for key in PATH_CHECKS},
    }
