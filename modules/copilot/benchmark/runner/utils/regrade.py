"""Update outdated question or wow rubrics using saved dialogues and the local Codex CLI."""
import argparse
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
from pathlib import Path

from case_archive import CaseArchive, case_filename
from report import save_reports, write_json
from tester import CodexTester, TesterError, QUESTIONS_RUBRIC_VERSION, WOW_RUBRIC_VERSION


def add_parser(commands):
    parser = commands.add_parser("regrade", help=__doc__)
    parser.add_argument("metric", choices=("questions", "wow"))
    parser.add_argument("directory", type=Path, help="saved run directory")
    parser.add_argument("--workers", type=int, default=argparse.SUPPRESS)
    parser.add_argument("--codex", default=argparse.SUPPRESS)
    parser.set_defaults(handler=regrade_reports)


def regrade(report, metric, evaluate):
    old = report["metrics"]
    error_key = f"{metric}_regrade_error"
    try:
        result = evaluate(report, report["snapshot"])
    except (TesterError, ValueError, KeyError) as error:
        report[error_key] = str(error)
        print(f"{case_filename(report)}: ERROR {error}", flush=True)
    else:
        history = "previous_question_metrics" if metric == "questions" else "previous_wow_metrics"
        report.setdefault(history, []).append({key: old[key] for key in result if key in old})
        old.update(result)
        report.pop(error_key, None)
    return report


def regrade_reports(args):
    run_info = json.loads((args.directory / "run.json").read_text(encoding="utf-8"))
    tester = CodexTester(args.codex)
    version_key = f"{args.metric}_rubric_version"
    if args.metric == "questions":
        version, evaluate = QUESTIONS_RUBRIC_VERSION, tester.evaluate_questions
    else:
        version, evaluate = WOW_RUBRIC_VERSION, tester.evaluate_wow
    reports = []
    tasks = []
    archive = CaseArchive(args.directory)
    for report in archive.reports():
        if not report.get("completed"):
            continue
        metrics = report.get("metrics")
        if metrics and metrics.get(version_key) != version and report.get("snapshot"):
            tasks.append(report)
        else:
            reports.append(report)
    if tasks:
        tester.check()
        with ThreadPoolExecutor(max_workers=args.workers) as executor:
            futures = [executor.submit(regrade, report, args.metric, evaluate) for report in tasks]
            for future in as_completed(futures):
                updated = future.result()
                archive.save(updated)
                reports.append(updated)
    if reports and all((report.get("metrics") or {}).get(version_key) == version for report in reports):
        run_info[version_key] = version
    write_json(args.directory / "run.json", run_info)
    summary = save_reports(args.directory, reports, run_info)
    key = "no_dumb_questions" if args.metric == "questions" else "wow_effect"
    print(json.dumps({key: summary["overall"][key], "rubric_version": run_info.get(version_key),
                      "by_variant": {name: group["overall"][key] for name, group in summary["by_variant"].items()}},
                     ensure_ascii=False))
