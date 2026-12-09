import json
import os

import httpx
from pydantic import BaseModel, ConfigDict, Field


EXPRESSION_CHECK_BATCHES = 2


class ExpressionCase(BaseModel):
    model_config = ConfigDict(extra="forbid", str_strip_whitespace=True)

    label: str = Field(min_length=1, max_length=120)
    expression: str = Field(min_length=1, max_length=2048)
    variables_json: str = Field(min_length=2, max_length=8000)


class ExpressionChecks(BaseModel):
    model_config = ConfigDict(extra="forbid")

    cases: list[ExpressionCase] = Field(min_length=1, max_length=6)


CHECK_EXPRESSIONS_TOOL = {
    "type": "function",
    "name": "check_expressions",
    "description": (
        "Evaluate exact CEL expressions from a workflow on synthetic inputs with the System1 evaluator. "
        "Batch concrete cases. variables_json is a JSON object of the CEL roots you use, "
        "for example {\"dialog\":{}} for an empty dialog. Compare results with the intended branch or value. "
        "Use only synthetic values, omit optional keys to test their absence, and include no credentials. "
        "This checks expressions only and performs no workflow actions."
    ),
    "strict": True,
    "parameters": ExpressionChecks.model_json_schema(),
}


def expression_checker_url(action="preview"):
    validator = os.getenv("WORKFLOW_VALIDATOR_URL", "").strip().rstrip("/")
    return f"{validator}/internal/workflow-validator/cel/{action}" if validator else None


def check_expressions(arguments):
    try:
        cases = ExpressionChecks.model_validate_json(arguments).cases
        checks = [{"expression": case.expression, "variables": json.loads(case.variables_json)} for case in cases]
        if not all(isinstance(check["variables"], dict) for check in checks):
            raise ValueError("variables_json must be an object")
    except (ValueError, RecursionError):
        return {"error": "Provide up to six labelled CEL cases, each with a JSON object of synthetic variables."}

    url = expression_checker_url()
    if not url:
        return {"error": "Runtime expression checking is unavailable. Trace the relevant inputs explicitly."}
    try:
        with httpx.Client(timeout=5, trust_env=False) as client:
            response = client.post(url, json=checks)
        response.raise_for_status()
        results = response.json()
        if not isinstance(results, list) or len(results) != len(cases) or any(
            not isinstance(result, dict) or set(result) not in ({"result"}, {"error"}) for result in results
        ):
            raise ValueError("Invalid evaluation response")
    except (httpx.HTTPError, httpx.InvalidURL, ValueError, RecursionError):
        return {"error": "Runtime expression checking is unavailable. Trace the relevant inputs explicitly."}
    return {"cases": [
        {"label": case.label, **check, **result}
        for case, check, result in zip(cases, checks, results, strict=True)
    ]}



def block_expression_issues(blocks) -> list[str] | None:
    if not blocks:
        return []
    url = expression_checker_url("validate-blocks")
    if not url:
        return None
    request = [{**block, "metadata": json.dumps(block["metadata"], ensure_ascii=False)} for block in blocks]
    for _ in range(2):
        try:
            with httpx.Client(timeout=5, trust_env=False) as client:
                response = client.post(url, json=request)
            response.raise_for_status()
            issues = response.json()
        except (httpx.HTTPError, httpx.InvalidURL, ValueError, RecursionError):
            continue
        if isinstance(issues, list) and all(isinstance(issue, str) for issue in issues):
            return issues
    return None
