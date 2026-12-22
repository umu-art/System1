"""Recalculate deterministic readiness metrics without sending any requests."""
import json
from pathlib import Path

from case_archive import CaseArchive
from metrics import assess, strict_ready, summarize
from report import save_reports, variant_metrics, write_json


def rescore(report):
    final = report.get("snapshot")
    if not final:
        return report
    previous_ready_turn = report.get("turns_to_ready")
    ready_turns = [turn["turn"] for turn in report.get("turns", [])
                   if turn.get("metric_evidence") and strict_ready(turn["metric_evidence"])]
    if previous_ready_turn is not None:
        ready_turns.append(previous_ready_turn)
    # Older result files have only the last complete snapshot. Count the last
    # observed qualifying turn if no earlier qualifying state can be verified.
    if strict_ready(final) and report.get("turns"):
        ready_turns.append(report["turns"][-1]["turn"])
    report["assessment"] = assess(final)
    report["ready"] = bool(ready_turns)
    report["turns_to_ready"] = min(ready_turns) if ready_turns else None
    report["ready_rule"] = "validated_or_only_credentials_pending"
    return report


def add_parser(commands):
    parser = commands.add_parser("rescore", help=__doc__)
    parser.set_defaults(handler=rescore_reports)
    parser.add_argument("directory", type=Path, help="saved run directory")
    parser.add_argument("--preview", action="store_true", help="read completed results without modifying files")


def rescore_reports(args):
    run_info = json.loads((args.directory / "run.json").read_text(encoding="utf-8"))
    archive = CaseArchive(args.directory)
    reports = [rescore(report) for report in archive.reports() if report.get("completed")]
    if not args.preview:
        archive.save(*reports)
        run_info["ready_rule"] = "validated_or_only_credentials_pending"
        write_json(args.directory / "run.json", run_info)
        save_reports(args.directory, reports, run_info)
    print(json.dumps({**summarize(reports), "by_variant": variant_metrics(reports, run_info)}, ensure_ascii=False, indent=2))
