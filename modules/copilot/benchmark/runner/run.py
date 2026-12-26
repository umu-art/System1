"""Run the System1 creation benchmark using the existing local Codex login."""
import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime
import hashlib
import json
from pathlib import Path
import time

from case_archive import ARCHIVE_NAME, CaseArchive
from client import CopilotClient, DEFAULT_BASE_URL, StageError
from dataset import CONTINUATIONS, DIFFICULTIES, VARIANTS, load_cases
from metrics import assess, last_reply, strict_ready
from product import PRODUCT_VERSION
from report import save_reports, write_json
from tester import CodexTester, MODEL, REASONING_EFFORT, TesterError
from utils import regrade, rescore


ROOT = Path(__file__).resolve().parents[1]
MAX_TURNS = 9
MAX_QUESTIONS = 6
MAX_CONTINUATIONS = 2
REPAIR_STATUSES = {"validation_failed", "validation_pending", "behavior_failed", "no_graph", "draft", "missing_capability", "ready_with_warnings"}


def case_key(case):
    return case.get("variant", "synthetic"), case["id"]


def progress(event, **details):
    print(json.dumps({"event": event, **details}, ensure_ascii=False), flush=True)


def current_questions(state):
    last_turn = sum(message.get("role") == "user" for message in state.get("dialog", []))
    return any(event.get("tool") == "ask_owner" and event.get("turn") == last_turn
               for event in state.get("trace", [])) or last_reply(state).strip().endswith("?")


def record_turn(report, state, text):
    assessment = assess(state)
    turn = len(report["turns"]) + 1
    metric_evidence = {"specification": state.get("specification"), "validation": state.get("validation"),
                       "workflow_builds": state.get("workflow_builds"),
                       "workflow_configuration": state.get("workflow_configuration")}
    report["turns"].append({"turn": turn, "owner": text, "assessment": assessment, "metric_evidence": metric_evidence})
    report["snapshot"] = state
    report["assessment"] = assessment
    report["status"] = assessment["status"]
    report["owner_turns"] = turn
    report.pop("pending_owner", None)
    if strict_ready(state):
        report["ready"] = True
        report["turns_to_ready"] = turn
    return assessment


def run_case(case, archive, client, tester):
    report = {"id": case["id"], "task": case["task"], "category": case.get("category", "System1"),
              "variant": case["variant"], "language": case["language"],
              "difficulty": case["difficulty"], "expected": case.get("expected", "ready"), "query": case["query"],
              "reference_request": case.get("reference_request", case["query"]), "owner_facts": case.get("owner_facts", ""),
              "prompt_sha256": hashlib.sha256(case["query"].encode("utf-8")).hexdigest(),
              "tester_model": MODEL, "tester_reasoning_effort": REASONING_EFFORT,
              "stage": client.base_url, "turns": [], "turns_to_ready": None, "ready": False}
    started = time.monotonic()
    state = None
    progress("case_started", id=case["id"], variant=report["variant"], task=case["task"])
    try:
        previous = archive.get(case)
        if previous and not previous.get("completed") and previous.get("session_id"):
            try:
                state = client.snapshot(previous["session_id"])
                report = previous
                report.setdefault("variant", case.get("variant", "synthetic"))
                report["resumed"] = True
                owner_messages = [message["content"] for message in state.get("dialog", []) if message.get("role") == "user"]
                for message in owner_messages[len(report["turns"]):]:
                    record_turn(report, state, message)
                report["snapshot"] = state
                report["assessment"] = assess(state)
                report["status"] = report["assessment"]["status"]
                progress("case_resumed", id=case["id"], variant=report["variant"], turns=len(report["turns"]), session_id=state["id"])
            except StageError as error:
                if error.status != 404:
                    raise
                report["expired_session_id"] = previous["session_id"]
        if state is None:
            state = client.create_session()
            report["session_id"] = state["id"]
            report["snapshot"] = state
        archive.save(report)
        repair_text = CONTINUATIONS[case["language"]]
        for turn in range(len(report["turns"]) + 1, MAX_TURNS + 1):
            if report["ready"]:
                break
            continuations = sum(item["owner"] == repair_text for item in report["turns"][1:])
            questions = max(0, len(report["turns"]) - 1 - continuations)
            if report.get("pending_owner"):
                text = report["pending_owner"]
            elif not report["turns"]:
                text = case["query"]
            elif current_questions(state) and questions < MAX_QUESTIONS:
                text = tester.owner_reply(case, state)
            elif (report["assessment"]["status"] in REPAIR_STATUSES and continuations < MAX_CONTINUATIONS
                  and case.get("expected") != "early_refusal"):
                text = repair_text
            else:
                break
            if any(previous["owner"] == text and previous["assessment"]["reply"] == last_reply(state)
                   for previous in report["turns"]):
                break
            report["pending_owner"] = text
            archive.save(report)
            state = client.submit(state, text)
            assessment = record_turn(report, state, text)
            archive.save(report)
            progress("turn_done", id=case["id"], variant=report["variant"], turn=turn, status=assessment["status"])
    except StageError as error:
        report["status"] = "request_error"
        report["error"] = str(error)
    except TesterError as error:
        report["status"] = "tester_error"
        report["error"] = str(error)
    except (ValueError, KeyError) as error:
        report["status"] = "runner_error"
        report["error"] = f"{type(error).__name__}: {error}"

    if state is not None and report["turns"]:
        try:
            report["metrics"] = tester.evaluate(case, state)
        except (TesterError, ValueError, KeyError) as error:
            report["judge_error"] = str(error)
        if report["ready"]:
            archive.save(report)
            try:
                report["product_review"] = tester.evaluate_product(case, state)
                report.pop("product_error", None)
            except (TesterError, ValueError, KeyError) as error:
                report["product_error"] = str(error)
    report["owner_turns"] = len(report["turns"])
    report["elapsed_seconds"] = round(time.monotonic() - started, 1)
    report["completed"] = True
    archive.save(report)
    progress("case_done", id=case["id"], variant=report["variant"], task=case["task"], status=report.get("status"),
             ready=report["ready"], turns=report["owner_turns"], elapsed_seconds=report["elapsed_seconds"],
             error=report.get("error") or report.get("judge_error") or report.get("product_error"))
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base-url", help=f"Copilot endpoint (default: {DEFAULT_BASE_URL})")
    parser.add_argument("--dataset", type=Path, default=ROOT / "datasets",
                        help="dataset directory or full JSON file; humanlike.json is read alongside it")
    parser.add_argument("--workers", type=int, default=3, help="parallel cases within one difficulty level")
    parser.add_argument("--difficulty", choices=DIFFICULTIES)
    parser.add_argument("--ids", type=int, nargs="+", help="run selected case IDs only")
    parser.add_argument("--variant", choices=VARIANTS, help="dataset prompts to run (default: synthetic)")
    parser.add_argument("--copilot-model", help="record the tested Copilot model in the report")
    parser.add_argument("--copilot-reasoning", help="record the tested Copilot reasoning setting in the report")
    parser.add_argument("--codex", default="codex", help="path to the authorized Codex CLI executable")
    destination = parser.add_mutually_exclusive_group()
    destination.add_argument("--output", type=Path, help="new results directory")
    destination.add_argument("--resume", type=Path, help="resume an existing results directory")
    parser.add_argument("--dry-run", action="store_true", help="list the selected cases without network or model calls")
    commands = parser.add_subparsers(dest="command")
    rescore.add_parser(commands)
    regrade.add_parser(commands)
    args = parser.parse_args()
    if args.workers < 1:
        parser.error("--workers must be at least one")

    if args.command:
        if args.dry_run or args.resume or args.output:
            parser.error("--dry-run, --resume and --output apply only to new or resumed benchmark runs")
        args.handler(args)
        return

    previous_run = json.loads((args.resume / "run.json").read_text(encoding="utf-8")) if args.resume else None
    variant = args.variant or (previous_run.get("variant", "synthetic") if previous_run else "synthetic")
    if previous_run and variant != previous_run.get("variant", "synthetic"):
        parser.error("The resumed run must use the original dataset variant")
    model_metadata = {}
    for field in ("copilot_model", "copilot_reasoning"):
        previous_value = previous_run.get(field) if previous_run else None
        value = getattr(args, field)
        if previous_value is not None and value is not None and previous_value != value:
            parser.error(f"The resumed run must use the original {field}")
        if value is not None or previous_value is not None:
            model_metadata[field] = value if value is not None else previous_value
    cases, hashes = load_cases(args.dataset, variant)
    dataset_hash = hashes["synthetic"]
    if args.difficulty:
        cases = [case for case in cases if case["difficulty"] == args.difficulty]
    if args.ids:
        matching = [case for case in cases if case["id"] in args.ids]
        if {case["id"] for case in matching} != set(args.ids):
            parser.error("Some requested IDs are not in the selected dataset or difficulty")
        cases = matching
    if not cases:
        parser.error("No cases selected")
    base_url = (args.base_url or (previous_run["base_url"] if previous_run else DEFAULT_BASE_URL)).rstrip("/")
    if previous_run:
        if base_url != previous_run["base_url"]:
            parser.error("The resumed run must use the original Copilot endpoint")
        original_ids = set(previous_run["case_ids"])
        cases = [case for case in cases if case["id"] in original_ids]
        if {case["id"] for case in cases} != original_ids or (args.ids and set(args.ids) != original_ids):
            parser.error("The resumed run must use the original case selection")
        original_hashes = previous_run.get("dataset_hashes", {"synthetic": previous_run["dataset_sha256"]})
        if (original_hashes != hashes or previous_run["tester_model"] != MODEL
                or previous_run["tester_reasoning_effort"] != REASONING_EFFORT):
            parser.error("The dataset or tester changed. Start a new run instead of mixing results.")
    case_ids = list(dict.fromkeys(case["id"] for case in cases))
    selected_count = len(cases)
    if args.dry_run:
        progress("plan", base_url=base_url, tester_model=MODEL, tester_reasoning_effort=REASONING_EFFORT,
                 workers=args.workers, max_owner_turns=MAX_TURNS, dataset_sha256=dataset_hash, dataset_hashes=hashes,
                 variant=variant, **model_metadata, cases=[{"id": case["id"], "variant": case["variant"], "task": case["task"],
                                         "difficulty": case["difficulty"]} for case in cases])
        return

    output = args.resume or args.output or ROOT / "reports" / datetime.now().strftime("%Y%m%d-%H%M%S")
    output = output.resolve()
    info_path = output / "run.json"
    reports = []
    if args.resume:
        run_info = previous_run
        archive = CaseArchive(output)
        reports = [report for report in archive.reports() if report.get("completed")]
        completed = {case_key(report) for report in reports}
        cases = [case for case in cases if case_key(case) not in completed]
    else:
        if info_path.exists() or (output / ARCHIVE_NAME).exists():
            parser.error("Results already exist at --output; use --resume instead")
        run_info = {"base_url": base_url, "tester_model": MODEL, "tester_reasoning_effort": REASONING_EFFORT,
                    "dataset_sha256": dataset_hash, "case_ids": case_ids, "max_owner_turns": MAX_TURNS,
                    "product_rubric_version": PRODUCT_VERSION,
                    "dataset_hashes": hashes, "variant": variant, "selected_count": selected_count,
                    "start_time": datetime.now().astimezone().isoformat(), "creation_only": True}

    run_info.update(model_metadata)
    client = CopilotClient(base_url)
    tester = CodexTester(args.codex)
    if cases:
        tester.check()
        stage_info = client.info()
        if stage_info.get("service") != "s1-scenario-builder":
            raise StageError("The endpoint is not a System1 Copilot service")
        run_info["service_info"] = stage_info
    run_info.setdefault("worker_history", []).append({"workers": args.workers, "time": datetime.now().astimezone().isoformat()})
    if not args.resume:
        output.mkdir(parents=True, exist_ok=True)
        archive = CaseArchive(output, create=True)
    write_json(info_path, run_info)
    progress("run_started", output=str(output), variant=variant, selected=selected_count, remaining=len(cases), workers=args.workers,
             tester_model=MODEL, tester_reasoning_effort=REASONING_EFFORT, base_url=base_url)
    # Finish a difficulty level before scheduling the next, so intermediate reports are comparable.
    for level in DIFFICULTIES:
        level_cases = [case for case in cases if case["difficulty"] == level]
        if not level_cases:
            continue
        progress("difficulty_started", difficulty=level, count=len(level_cases))
        with ThreadPoolExecutor(max_workers=args.workers) as executor:
            futures = {executor.submit(run_case, case, archive, client, tester): case for case in level_cases}
            for future in as_completed(futures):
                reports.append(future.result())
                save_reports(output, reports, run_info)
        progress("difficulty_done", difficulty=level)
    summary = save_reports(output, reports, run_info)
    progress("run_done", summary=str(output / "summary.md"), metrics=summary["overall"], by_variant=summary["by_variant"])


if __name__ == "__main__":
    try:
        main()
    except (StageError, TesterError, OSError, ValueError) as error:
        raise SystemExit(str(error)) from None
