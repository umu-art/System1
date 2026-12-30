from collections import Counter
from statistics import mean, median

from product import summarize_product


def last_reply(state):
    return next((message["content"] for message in reversed(state.get("dialog", []))
                 if message.get("role") == "assistant"), "")


def asks_owner(state, previous_trace_count):
    new_events = state.get("trace", [])[previous_trace_count:]
    return any(event.get("tool") == "ask_owner" for event in new_events) or last_reply(state).strip().endswith("?")


def only_credentials_pending(build, configuration):
    pending_count = build.get("configuration_pending", 0)
    if not pending_count or not configuration:
        return False
    pending = [field for section in configuration.get("blocks") or []
               for field in section.get("fields") or [] if field.get("confirmed") is False]
    return len(pending) == pending_count and all(field.get("secret") is True for field in pending)


def graph_ready(build, configuration=None):
    if (not build or build.get("block_issues") or build.get("workflow_issues")
            or build.get("expression_check_pending") or build.get("needs_rebuild") or build.get("rebuild_issues")
            or any(finding.get("kind") == "missing_capability" for finding in build.get("findings") or [])):
        return False
    if build.get("status") == "ready" and not build.get("configuration_pending"):
        return True
    # A draft with a completed behavioral review and only missing user-owned
    # credentials counts as ready for the benchmark, regardless of UI status.
    return (build.get("status") == "draft" and build.get("workflow_issues") == []
            and all(finding.get("kind") == "integration_configuration" for finding in build.get("findings") or [])
            and only_credentials_pending(build, configuration))


def strict_ready(state):
    builds = state.get("workflow_builds") or []
    validation = state.get("validation")
    workflows = (state.get("specification") or {}).get("workflows") or []
    configuration = state.get("workflow_configuration") or []
    return bool(workflows and len(builds) == len(workflows) and validation is not None
                and not validation.get("specification_issues") and not validation.get("blocking_questions")
                and all(graph_ready(build, configuration[index] if index < len(configuration) else None)
                        for index, build in enumerate(builds)))


def assess(state):
    builds = state.get("workflow_builds") or []
    configuration = state.get("workflow_configuration") or []
    validation = state.get("validation") or {}
    reasons = [{"kind": "specification", "message": message} for message in validation.get("specification_issues") or []]
    reasons.extend({"kind": "question", "message": message} for message in validation.get("blocking_questions") or [])
    graphs = []
    for index, build in enumerate(builds):
        if not build:
            continue
        title = build.get("workflow", f"Workflow {index + 1}")
        graphs.append({"workflow_index": index, "title": title, "status": build.get("status"),
                       "ready": graph_ready(build, configuration[index] if index < len(configuration) else None), "block_count": build.get("block_count", 0),
                       "configuration_pending": build.get("configuration_pending", 0)})
        for field, kind in (("block_issues", "structure"), ("workflow_issues", "behavior"), ("rebuild_issues", "rebuild")):
            for issue in build.get(field) or []:
                message = issue.get("message", str(issue)) if isinstance(issue, dict) else str(issue)
                reasons.append({"kind": kind, "workflow": title, "message": message})
        for finding in build.get("findings") or []:
            reasons.append({"kind": finding.get("kind"), "workflow": title, "message": finding.get("message", "")})
        if build.get("needs_rebuild"):
            reasons.append({"kind": "rebuild", "workflow": title, "message": "Сохранённый граф требует пересборки."})
        if build.get("expression_check_pending"):
            reasons.append({"kind": "cel", "workflow": title, "message": "Проверка CEL не выполнена."})
        if (build.get("status") == "draft" and build.get("workflow_issues") is None
                and not build.get("block_issues") and not build.get("needs_rebuild")
                and not any(finding.get("kind") == "missing_capability" for finding in build.get("findings") or [])):
            reasons.append({"kind": "review_pending", "workflow": title,
                            "message": "Семантическая проверка последней версии графа ещё не выполнена."})
        if build.get("configuration_pending"):
            reasons.append({"kind": "configuration", "workflow": title,
                            "message": f"Не заполнено полей интеграции: {build['configuration_pending']}"})
    if not graphs or any(build is None for build in builds):
        for event in reversed(state.get("trace", [])):
            if event.get("tool") != "build_workflow_blocks":
                continue
            result = event.get("result") or {}
            if isinstance(result, dict):
                if result.get("error"):
                    reasons.append({"kind": "tool_error", "message": result["error"]})
                for issue in result.get("block_issues") or []:
                    reasons.append({"kind": "structure", "message": str(issue)})
                for error in result.get("build_errors") or []:
                    for issue in (error.get("summary") or {}).get("block_issues") or []:
                        reasons.append({"kind": "structure", "message": str(issue)})
            break
        reasons.append({"kind": "missing_graph", "message": "Не все графы созданы."})
    kinds = {reason["kind"] for reason in reasons}
    if strict_ready(state) and all(build.get("status") == "ready" for build in builds):
        status = "ready"
    elif builds and all(build and build.get("status") == "ready" for build in builds):
        status = "ready_with_warnings"
    elif kinds & {"structure", "rebuild", "specification", "cel", "tool_error"}:
        status = "validation_failed"
    elif "review_pending" in kinds:
        status = "validation_pending"
    elif "missing_capability" in kinds:
        status = "missing_capability"
    elif kinds & {"question", "owner_decision"} and not graphs:
        status = "needs_owner"
    elif "missing_graph" in kinds:
        status = "no_graph"
    elif "behavior" in kinds:
        status = "behavior_failed"
    elif kinds & {"configuration", "integration_configuration"}:
        status = "configuration_pending"
    elif kinds & {"question", "owner_decision"}:
        status = "needs_owner"
    else:
        status = "draft"
    return {"status": status, "benchmark_ready": strict_ready(state), "graphs": graphs, "reasons": reasons, "reply": last_reply(state)}


def rate(numerator, denominator):
    return round(100 * numerator / denominator, 2) if denominator else None


def summarize(reports):
    count = len(reports)
    ready = sum(report["ready"] for report in reports)
    judgments = [report["metrics"] for report in reports if report.get("metrics") is not None]
    applicable = [verdict for verdict in judgments if verdict["solutions_applicable"]]
    turns = [report["turns_to_ready"] for report in reports if report["turns_to_ready"] is not None]
    graphs = [graph for report in reports for graph in report.get("assessment", {}).get("graphs", [])]
    graph_count = sum(len((report.get("snapshot", {}).get("specification") or {}).get("workflows") or [])
                      for report in reports)

    def boolean_metric(key, values):
        passed = sum(value[key] for value in values)
        return {"passed": passed, "evaluated": len(values), "rate": rate(passed, len(values))}

    question_judgments = [verdict for verdict in judgments if isinstance(verdict.get("question_assessments"), list)]
    dumb_total = sum(verdict["no_dumb_questions_count"] for verdict in question_judgments)
    question_total = sum(len(verdict["question_assessments"]) for verdict in question_judgments)
    return {"total": count, "ready_count": ready, "ready_rate": rate(ready, count),
            **summarize_product(reports),
            "graph_ready_count": sum(graph["ready"] for graph in graphs), "declared_graph_count": graph_count,
            "statuses": dict(Counter(report.get("status") for report in reports)),
            "judged": len(judgments), "wow_effect": boolean_metric("wow_effect", judgments),
            "no_dumb_questions": {"dumb_count": dumb_total, "total_questions": question_total,
                                  "dumb_rate": rate(dumb_total, question_total),
                                  "evaluated_sessions": len(question_judgments)},
            "solutions_over_problems": {**boolean_metric("solutions_over_problems", applicable),
                                        "not_applicable": len(judgments) - len(applicable)},
            "commands_hygiene": boolean_metric("commands_hygiene", judgments),
            "turns_to_ready": {"count": len(turns), "average": round(mean(turns), 2) if turns else None,
                               "median": median(turns) if turns else None, "min": min(turns) if turns else None,
                               "max": max(turns) if turns else None}}
