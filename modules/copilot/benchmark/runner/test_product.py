import csv
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from case_archive import CaseArchive
from dataset import CONTINUATIONS
from metrics import summarize
from product import (CHECKS, MESSAGE_QUALITY, PRODUCT_VERSION, block_descriptions, product_evidence,
                     product_row, validate_review)
from report import METRIC_DESCRIPTIONS, message_quality_value, metric_value, save_reports, write_json
from run import main, run_case
from tester import CodexTester, MODEL, REASONING_EFFORT, TesterError


def verdict(**changes):
    return {
        **{k: {"verdict": changes.get(k, "pass"), "reason": "Evidence"} for k in CHECKS},
        MESSAGE_QUALITY: {"verdict": changes.get(MESSAGE_QUALITY, "1"), "reason": "Clear baseline text"},
        "owner_actions": [], "external_steps": [],
    }


def record(i=1, ready=True):
    return {
        "id": i, "task": f"Service {i}", "query": "Plan a trip", "variant": "synthetic",
        "difficulty": "simple", "ready": ready, "owner_turns": 2,
        "turns_to_ready": 2 if ready else None, "completed": True,
        "snapshot": {"dialog": [{"role": "user", "content": "Plan a trip"},
                                {"role": "user", "content": CONTINUATIONS["en"]}],
                     "workflow_configuration": [], "workflow_blocks": [[{"id": "a", "type": "sample"}]]},
    }


def reviewed(i=1, **changes):
    return {**record(i), "product_review": validate_review(verdict(**changes), [])}


class ProductReviewTest(unittest.TestCase):
    def test_display_rounds_the_counts_once(self):
        self.assertEqual(metric_value({"passed": 40, "evaluated": 94, "rate": 42.55}), "40/94 (42,6%)")
        self.assertEqual(metric_value({"passed": 36, "evaluated": 89, "rate": 40.45}), "36/89 (40,4%)")

    def test_unknown_scope_keeps_the_whole_denominator(self):
        stats = summarize([reviewed(), reviewed(2, full_scope_rate="unknown"), record(3, False)])
        self.assertEqual(stats["full_scope_rate"]["rate"], 33.33)
        self.assertEqual(stats["full_scope_rate"]["unknown"], 1)
        self.assertEqual(stats["scope_among_ready"]["rate"], 50)
        self.assertIsNone(summarize([record(1), record(2, False)])["full_scope_rate"]["rate"])

    @patch("run.progress")
    @patch("run.CopilotClient")
    @patch("run.CodexTester")
    def test_creation_grades_the_final_ready_service_only(self, tester, client, progress):
        service = client.return_value
        service.base_url = "test"
        service.create_session.return_value = {"id": "test"}
        state = {**record()["snapshot"], "id": "test", "validation": {}, "specification": {"workflows": [{}]},
                 "workflow_builds": [{"status": "ready"}]}
        service.submit.return_value = state
        case = {**record(), "language": "en", "reference_request": "Detailed owner brief"}
        tester.return_value.evaluate.return_value = None
        tester.return_value.evaluate_product.return_value = reviewed()["product_review"]
        with tempfile.TemporaryDirectory() as folder:
            archive = CaseArchive(Path(folder), create=True)
            report = run_case(case, archive, service, tester.return_value)
            tester.return_value.evaluate_product.assert_called_once_with(case, state)
            self.assertTrue(report["ready"])
            self.assertEqual(archive.get(case)["product_review"], reviewed()["product_review"])
            tester.return_value.evaluate_product.side_effect = TesterError("offline")
            failed_review = run_case({**case, "id": 2}, archive, service, tester.return_value)
            self.assertTrue(failed_review["ready"])
            self.assertEqual(failed_review["product_error"], "offline")
            self.assertEqual(summarize([failed_review])["runtime_realism_rate"]["missing"], 1)
            service.submit.return_value = {"id": "test", "dialog": [], "workflow_builds": []}
            stopped = run_case({**case, "id": 3, "expected": "early_refusal"}, archive, service, tester.return_value)
            self.assertFalse(stopped["ready"])
            self.assertEqual(tester.return_value.evaluate_product.call_count, 2)

    def test_denominators_and_independent_verdicts(self):
        rows = [reviewed(1, message_quality="0", graceful_degradation_rate="na", memory="na"),
                reviewed(2, message_quality="2", runtime_realism_rate="fail", end_user_ux_pass="unknown",
                         privacy="fail", full_scope_rate="fail", graceful_degradation_rate="fail"),
                record(3, False), record(4)]
        result = summarize(rows)
        self.assertEqual(result["ready_count"], 3)
        self.assertEqual(result["product_reviewed"], 2)
        self.assertEqual(result["full_scope_rate"]["evaluated"], 3)
        self.assertEqual(result["full_scope_rate"]["missing"], 1)
        self.assertEqual(result["scope_among_ready"]["evaluated"], 2)
        self.assertEqual(result["message_quality"]["average"], 1.0)
        self.assertEqual(result["message_quality"]["adequate_rate"], 50)
        self.assertEqual(result["message_quality"]["counts"], {"0": 1, "1": 0, "2": 1})
        self.assertEqual(result["product_craft"]["memory"]["evaluated"], 1)
        self.assertEqual(result["product_craft"]["privacy"]["rate"], 50)
        self.assertEqual(set(result["product_craft"]), {"memory", "promises", "privacy"})
        self.assertEqual(result["graceful_degradation_rate"]["rate"], 0)
        self.assertEqual(result["graceful_degradation_rate"]["not_applicable"], 1)
        self.assertEqual(result["end_user_ux_pass"]["unknown"], 1)
        self.assertEqual(result["runtime_realism_rate"]["rate"], 50)
        self.assertEqual(result["owner_launch_friction"]["totals"]["reminders"], 3)
        self.assertEqual(result["extra_owner_turns_all"], 4)
        self.assertIsNone(summarize([])["message_quality"]["average"])

    def test_no_secret_values_in_product_evidence_and_dedup_inside_service(self):
        r = reviewed()
        state = r["snapshot"]
        field = {"origin": "a", "name": "credential:key", "secret": True, "confirmed": False, "value": "NEVER_SEND"}
        state["workflow_configuration"] = [
            {"blocks": [{"fields": [field, {**field, "origin": "b"}]}]},
            {"blocks": [{"fields": [field, {"name": "model", "confirmed": True},
                                    {"name": "city", "confirmed": False, "secret": False}]}]},
        ]
        state["workflow_blocks"][0][0]["metadata"] = json.dumps(
            {"token": {"$secret": "key"}, "body": [{"$cel": "config.city"}, {"$cel": "config.missing"}]})
        state["service_settings"] = ["sales"]
        with patch.object(CodexTester, "respond", return_value=verdict()) as respond:
            CodexTester().evaluate_product(r, state)
            self.assertNotIn("NEVER_SEND", json.dumps(respond.call_args.args[1]))
        effort = product_row(r)["owner_launch_friction"]
        self.assertEqual(effort["unique_secrets"], 2)
        self.assertEqual(effort["origins"], 2)
        self.assertEqual(effort["pending_fields"], 4)
        self.assertEqual(effort["pending_nonsecret"], 1)
        self.assertEqual(effort["unmatched_parameters"], 1)
        self.assertEqual(effort["service_settings"], 1)
        self.assertEqual(summarize([r, r])["owner_launch_friction"]["totals"]["unique_secrets"], 4)

    def test_include_only_used_contracts_and_all_workflows(self):
        state = record()["snapshot"]
        state["workflow_blocks"].append([{"type": "other"}])
        with patch("product.block_descriptions", return_value={"sample": "S", "other": "O", "extra": "X"}):
            self.assertEqual(product_evidence(state)["contracts"], {"sample": "S", "other": "O"})
        with tempfile.TemporaryDirectory() as folder, patch("product.CATALOG", Path(folder) / "blocks.yaml") as path:
            block_descriptions.cache_clear()
            self.addCleanup(block_descriptions.cache_clear)
            path.write_text("blockTypes:\n  - type: sample\n    description: >-\n      test\n    schema: |-\n      {}", encoding="utf-8")
            self.assertEqual(block_descriptions(), {"sample": "test"})

    def test_unknown_is_not_success_and_bad_verdicts_are_rejected(self):
        self.assertEqual(product_row(reviewed(message_quality="unknown"))["message_quality"], "unknown")
        self.assertEqual(product_row(reviewed(message_quality="2"))["message_quality"], "2")
        bad = verdict()
        bad.pop("privacy")
        for value in [bad, verdict(full_scope_rate="na"), verdict(privacy="maybe"), verdict(message_quality="3"),
                      {**verdict(), "memory": {"verdict": "pass", "reason": ""}}]:
            with self.subTest(value=value), self.assertRaises(ValueError):
                validate_review(value, [])
        action = {"id": 1, "kind": "technical"}
        for actions in ([], [action, action], [{**action, "id": 2}], [{**action, "kind": "bad"}]):
            with self.assertRaises(ValueError):
                validate_review({**verdict(), "owner_actions": actions}, [{"id": 1}])
        r = record()
        r["product_review"] = validate_review({**verdict(), "owner_actions": [action],
                                               "external_steps": ["Create an account"]}, [{"id": 1}])
        self.assertEqual(product_row(r)["owner_launch_friction"]["technical"], 1)
        self.assertEqual(product_row(r)["owner_launch_friction"]["external_steps"], 1)

    @patch("sys.stdout", new_callable=io.StringIO)
    @patch("utils.regrade.CodexTester")
    def test_regrade_only_missing_ready_cases_can_resume(self, tester, stdout):
        with tempfile.TemporaryDirectory() as folder:
            out = Path(folder)
            info = {"case_ids": [1, 2, 3], "base_url": "test", "tester_model": "local", "tester_reasoning_effort": "xhigh"}
            write_json(out / "run.json", info)
            archive = CaseArchive(out, create=True)
            archive.save(reviewed(1), record(2), record(3, False))
            argv = ["run.py", "regrade", "product", str(out), "--workers", "1"]
            tester.return_value.evaluate_product.side_effect = [TesterError("interrupted"), reviewed(2)["product_review"]]
            with patch("sys.argv", argv), self.assertRaises(SystemExit):
                main()
            self.assertIn("product_regrade_error", CaseArchive(out).get(record(2)))
            with patch("sys.argv", argv):
                main()
                main()
            self.assertEqual(tester.return_value.evaluate_product.call_count, 2)
            result = CaseArchive(out).get(record(2))
            self.assertEqual(result["product_review"]["version"], PRODUCT_VERSION)
            self.assertNotIn("product_regrade_error", result)
            self.assertNotIn("product_review", CaseArchive(out).get(record(3)))
            self.assertEqual(result["snapshot"], record(2)["snapshot"])
            summary = json.loads((out / "summary.json").read_text(encoding="utf-8"))
            self.assertEqual(summary["overall"]["full_scope_rate"]["rate"], 66.67)
            self.assertEqual(summary["overall"]["product_reviewed"], 2)
            self.assertEqual(summary["by_variant"]["synthetic"]["overall"]["end_user_ux_pass"]["passed"], 2)
            self.assertEqual(summary["by_difficulty"]["simple"]["runtime_realism_rate"]["passed"], 2)

    def test_message_quality_scale_and_display(self):
        rows = [reviewed(1, message_quality="0"), reviewed(2, message_quality="1"),
                reviewed(3, message_quality="2"), reviewed(4, message_quality="unknown")]
        stats = summarize(rows)["message_quality"]
        self.assertEqual(stats["average"], 1.0)
        self.assertEqual(stats["adequate"], 2)
        self.assertEqual(stats["evaluated"], 3)
        self.assertEqual(stats["unknown"], 1)
        self.assertEqual(message_quality_value(stats), "1,00/2 (1/1/1) · ? 1")

    def test_single_local_judge_is_pinned_to_gpt_6_2_sol_xhigh(self):
        self.assertEqual(MODEL, "gpt-6.2-sol")
        self.assertEqual(REASONING_EFFORT, "xhigh")
        self.assertNotIn("startup_pass_rate", CHECKS)

        def fake_run(command, **kwargs):
            out_path = Path(command[command.index("--output-last-message") + 1])
            out_path.write_text(json.dumps({"reply": "ok"}), encoding="utf-8")
            self.assertEqual(command[1:4], ["exec", "--model", "gpt-6.2-sol"])
            self.assertIn('model_reasoning_effort="xhigh"', command)
            return type("R", (), {"returncode": 0, "stderr": ""})()

        with patch("tester.subprocess.run", side_effect=fake_run):
            self.assertEqual(CodexTester()._respond("hi", {"required": ["reply"]}), {"reply": "ok"})

    def test_regrade_v2_only_adds_message_quality_and_drops_legacy_fields(self):
        original = reviewed(runtime_realism_rate="fail")
        old = original["product_review"]
        mq = old.pop(MESSAGE_QUALITY)
        old["version"] = 2
        old["startup_pass_rate"] = {"verdict": "pass", "reason": "legacy"}
        old["tone_fit"] = {"verdict": "pass", "reason": "legacy"}
        with patch.object(CodexTester, "respond", return_value={MESSAGE_QUALITY: mq}) as respond:
            result = CodexTester().evaluate_product(original, original["snapshot"])
        self.assertEqual(respond.call_args.args[0], "message_quality")
        self.assertEqual(result["version"], PRODUCT_VERSION)
        self.assertEqual(result[MESSAGE_QUALITY], mq)
        self.assertEqual(result["runtime_realism_rate"]["verdict"], "fail")
        self.assertNotIn("startup_pass_rate", result)
        self.assertNotIn("tone_fit", result)

    def test_craft_checks_are_separate_and_keep_their_own_denominators(self):
        rows = [reviewed(1, memory="pass", promises="fail"),
                reviewed(2, memory="fail", privacy="na")]
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder)
            info = {"case_ids": [1, 2], "base_url": "test", "tester_model": "gpt-6.2-sol", "tester_reasoning_effort": "xhigh"}
            save_reports(path, rows, info)
            md = (path / "summary.md").read_text(encoding="utf-8")
        main = md.split("### Разбор оценок по графам")[0]
        self.assertIn("| 10.1 Работа с памятью ↑ | 1/2 (50,0%) |", main)
        self.assertIn("| 10.2 Выполнение обещаний ↑ | 1/2 (50,0%) |", main)
        self.assertIn("| 10.3 Приватность ↑ | 1/1 (100,0%) |", main)
        self.assertIn("| 11. Восстановление при сбое", main)
        self.assertEqual(main.count("Вау-эффект"), 1)
        self.assertNotIn("10.4", md)
        self.assertIn("| 10.1 Работа с памятью | 10.2 Выполнение обещаний |", md)

    def test_all_metrics_in_reports_and_legacy_rows(self):
        with tempfile.TemporaryDirectory() as folder:
            out = Path(folder)
            a, b = reviewed(), record()
            b["variant"] = "humanlike"
            info = {"variant": "both", "case_ids": [1], "base_url": "test",
                    "tester_model": "gpt-6.2-sol", "tester_reasoning_effort": "xhigh"}
            summary = save_reports(out, [a, b], info)
            self.assertEqual(len(METRIC_DESCRIPTIONS), 13)
            md = (out / "summary.md").read_text(encoding="utf-8")
            self.assertNotIn("startup_pass_rate", md)
            for key, *_ in METRIC_DESCRIPTIONS:
                self.assertIn(key, md)
                self.assertIn(key.strip("`"), summary["overall"])
            with (out / "metrics.csv").open(encoding="utf-8-sig") as file:
                x, y = csv.DictReader(file)
            self.assertEqual(x["message_quality"], "1")
            self.assertEqual(y["message_quality"], "")
            self.assertEqual(json.loads(x["owner_launch_friction"])["extra_turns"], 1)
            self.assertIsNone(summary["by_variant"]["humanlike"]["overall"]["full_scope_rate"]["rate"])


if __name__ == "__main__":
    unittest.main()
