from concurrent.futures import ThreadPoolExecutor
import io
import json
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

from case_archive import ARCHIVE_NAME, CaseArchive, case_filename
from client import CopilotClient
from dataset import CONTINUATIONS, load_cases
from report import write_json
import run


class CopilotClientTest(unittest.TestCase):
    def test_session_routes_with_host_or_service_url(self):
        for base in ("http://127.0.0.1:8080/", "https://example.test/api/scenario-builder/"):
            with self.subTest(base=base), patch("client.build_opener") as build:
                send = build.return_value.open
                send.return_value.__enter__.return_value.read.return_value = b"{}"
                client = CopilotClient(base)
                client.info()
                client.create_session()
                client.snapshot("abc")
                client.submit({"id": "abc"}, "Hello")
                requests = [call.args[0] for call in send.call_args_list]
                self.assertEqual([(req.method, req.selector) for req in requests], [
                    ("GET", "/api/scenario-builder/info"),
                    ("POST", "/api/scenario-builder/sessions"),
                    ("GET", "/api/scenario-builder/sessions/abc"),
                    ("POST", "/api/scenario-builder/sessions/abc/messages"),
                ])


class BenchmarkTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.source = self.root / "custom.json"
        self.alternative = self.root / "humanlike.json"
        self.case = {"id": 805, "task": "Travel / tickets", "difficulty": "simple",
                     "language": "en", "query": "Find a ticket for tomorrow.", "owner_facts": "One seat."}
        write_json(self.source, [self.case])

    def test_file_works_without_humanlike_and_without_sequential_ids(self):
        write_json(self.source, [self.case, {**self.case, "id": 2, "language": "ru"}])
        cases, hashes = load_cases(self.source, "synthetic")
        self.assertEqual([(c["id"], c["language"]) for c in cases], [(805, "en"), (2, "ru")])
        self.assertEqual(set(hashes), {"synthetic"})

    def test_invalid_input_fails_before_network_calls(self):
        for entries in ([], [self.case, self.case], [{**self.case, "language": ""}], [{**self.case, "query": " "}]):
            with self.subTest(entries=entries), self.assertRaises(ValueError):
                write_json(self.source, entries)
                load_cases(self.source, "synthetic")

    def test_alternatives_match_ids_even_when_reordered(self):
        write_json(self.root / "synthetic.json", [self.case, {**self.case, "id": 3}])
        write_json(self.alternative, [{"id": 3, "query": "Third"}, {"id": 805, "query": "Travel"}])
        cases, hashes = load_cases(self.root, "humanlike")
        self.assertEqual([case["query"] for case in cases], ["Travel", "Third"])
        self.assertEqual(set(hashes), {"humanlike", "synthetic"})
        write_json(self.alternative, [{"id": 3, "query": "Third"}, {"id": 55, "query": "Other"}])
        with self.assertRaisesRegex(ValueError, "missing IDs"):
            load_cases(self.root, "both")

    def test_parallel_checkpoints_preserve_all_cases_and_replace_old_turns(self):
        archive = CaseArchive(self.root, create=True)
        records = [{**self.case, "id": index, "task": "Билеты", "turn": 1} for index in range(18)]
        with ThreadPoolExecutor(max_workers=9) as workers:
            list(workers.map(archive.save, records))
        records[0]["turn"] = 2
        self.assertEqual(archive.get(records[0])["turn"], 1)
        archive.save(records[0])
        self.assertEqual(list(CaseArchive(self.root).reports()), records)
        with tarfile.open(archive.path, "r:gz") as packed:
            self.assertEqual(packed.getnames(), [f"cases/{case_filename(row)}" for row in records])
        original = archive.path.read_bytes()
        with patch.object(tarfile.TarFile, "addfile", side_effect=OSError("disk full")):
            with self.assertRaises(OSError):
                archive.save({**records[0], "turn": 3})
        self.assertEqual(archive.path.read_bytes(), original)
        self.assertEqual(archive.get(records[0]), records[0])
        self.assertFalse(list(self.root.glob("*.tmp")))

    def test_unavailable_or_damaged_archive_never_replaces_reports(self):
        write_json(self.root / "run.json", {})
        summary = self.root / "summary.md"
        summary.write_text("unchanged", encoding="utf-8")
        archive = self.root / ARCHIVE_NAME
        for data, error in [(None, "git lfs pull"), (b"version https://git-lfs.github.com/spec/v1\n", "git lfs pull"),
                            (b"invalid gzip data", "Invalid archive")]:
            if data is not None:
                archive.write_bytes(data)
            for command in (["rescore"], ["regrade", "wow"]):
                with patch("sys.argv", ["run.py", *command, str(self.root)]):
                    with self.assertRaisesRegex((FileNotFoundError, ValueError), error):
                        run.main()
            self.assertEqual(summary.read_text(encoding="utf-8"), "unchanged")
            self.assertEqual(archive.read_bytes() if archive.exists() else None, data)

    @patch("sys.stdout", new_callable=io.StringIO)
    @patch("run.CodexTester")
    @patch("run.CopilotClient")
    def test_resume_recovers_pending_turn_from_archive(self, client, tester, stdout):
        output = self.root / "partial"
        service = client.return_value
        service.base_url = "https://example.test"
        service.info.return_value = {"service": "s1-scenario-builder"}
        service.create_session.return_value = {"id": "session"}
        service.submit.side_effect = KeyboardInterrupt
        argv = ["run.py", "--dataset", str(self.source), "--base-url", service.base_url]
        with patch("sys.argv", argv + ["--output", str(output)]), self.assertRaises(KeyboardInterrupt):
            run.main()
        archive = CaseArchive(output)
        self.assertEqual(archive.get(self.case)["pending_owner"], self.case["query"])
        service.snapshot.return_value = {"id": "session", "dialog": [
            {"role": "user", "content": self.case["query"]}, {"role": "assistant", "content": "Done."}],
            "validation": {}, "specification": {"workflows": [{}]}, "workflow_builds": [{"status": "ready"}]}
        tester.return_value.evaluate.return_value = None
        tester.return_value.evaluate_product.return_value = None
        with patch("sys.argv", argv + ["--resume", str(output)]):
            run.main()
        service.snapshot.assert_called_once_with("session")
        service.create_session.assert_called_once()
        service.submit.assert_called_once()
        record = CaseArchive(output).get(self.case)
        self.assertTrue(record["completed"] and record["ready"])
        self.assertNotIn("pending_owner", record)

    @patch("sys.stdout", new_callable=io.StringIO)
    @patch("utils.regrade.CodexTester")
    @patch("run.CodexTester")
    @patch("run.CopilotClient")
    def test_both_variants_save_raw_evidence_and_resume(self, client, tester, grader, stdout):
        write_json(self.alternative, [{"id": 805, "language": "ru", "query": "Хочу билет."}])
        output = self.root / "experiment"
        service = client.return_value
        service.base_url = "https://example.test"
        service.info.return_value = {"service": "s1-scenario-builder", "env": "test"}
        service.create_session.side_effect = [{"id": "a"}, {"id": "b"}]

        def submit(state, text):
            dialog = [*state.get("dialog", []), {"role": "user", "content": text},
                      {"role": "assistant", "content": "Working."}]
            if len(dialog) == 2:
                return {"id": state["id"], "dialog": dialog, "workflow_builds": [None]}
            return {"id": state["id"], "dialog": dialog, "validation": {},
                    "specification": {"workflows": [{}]}, "workflow_builds": [{"status": "ready"}]}

        service.submit.side_effect = submit
        tester.return_value.evaluate_product.return_value = None
        tester.return_value.evaluate.return_value = {
            "solutions_applicable": False, "commands_hygiene": True, "wow_effect": False,
            "no_dumb_questions_count": 0, "question_assessments": [],
            "wow_rubric_version": 1, "questions_rubric_version": 1,
        }
        argv = ["run.py", "--dataset", str(self.source)]
        with patch("sys.argv", argv + ["--variant", "both", "--workers", "1", "--output", str(output),
                                      "--base-url", service.base_url]):
            run.main()
        sent = [call.args[1] for call in service.submit.call_args_list]
        self.assertEqual(sent, [self.case["query"], CONTINUATIONS["en"], "Хочу билет.", CONTINUATIONS["ru"]])
        summary = json.loads((output / "summary.json").read_text(encoding="utf-8"))
        self.assertEqual(summary["overall"]["ready_count"], 2)
        self.assertEqual(summary["overall"]["turns_to_ready"]["average"], 2)
        md = (output / "summary.md").read_text(encoding="utf-8")
        self.assertIn(f"({ARCHIVE_NAME})", md)
        self.assertNotIn("](cases/", md)
        archive = CaseArchive(output)
        self.assertEqual({p.name for p in output.iterdir()},
                         {"run.json", "summary.json", "summary.md", "metrics.csv", ARCHIVE_NAME})
        for row in summary["cases"]:
            self.assertIn(case_filename(row), md)
            report = archive.get(row)
            self.assertEqual(report["reference_request"], self.case["query"])
            self.assertEqual(report["snapshot"]["dialog"][0]["content"], report["query"])
        with patch("sys.argv", argv + ["--resume", str(output)]):
            run.main()
        self.assertEqual(service.create_session.call_count, 2)
        before_preview = (output / "summary.json").read_bytes()
        before_archive = archive.path.read_bytes()
        with patch("sys.argv", ["run.py", "rescore", str(output), "--preview"]):
            run.main()
        self.assertEqual((output / "summary.json").read_bytes(), before_preview)
        self.assertEqual(archive.path.read_bytes(), before_archive)
        with patch("sys.argv", ["run.py", "rescore", str(output)]):
            run.main()
        self.assertTrue(all(report.get("ready_rule") for report in CaseArchive(output).reports()))
        grader.return_value.evaluate_questions.return_value = {"questions_rubric_version": 2}
        grader.return_value.evaluate_wow.return_value = {"wow_rubric_version": 2}
        self.source.unlink()
        for metric in ("questions", "wow"):
            with patch("sys.argv", ["run.py", "regrade", metric, str(output), "--workers", "1"]):
                run.main()
        self.assertEqual(grader.return_value.evaluate_questions.call_count, 2)
        self.assertEqual(grader.return_value.evaluate_wow.call_count, 2)
        for report in CaseArchive(output).reports():
            self.assertEqual(report["metrics"]["questions_rubric_version"], 2)
            self.assertEqual(report["metrics"]["wow_rubric_version"], 2)
        self.assertFalse((output / "cases").exists())
        write_json(self.source, [self.case])
        write_json(self.alternative, [{"id": 805, "query": "Другой запрос"}])
        with patch("sys.argv", argv + ["--resume", str(output)]), patch("sys.stderr", io.StringIO()):
            with self.assertRaises(SystemExit):
                run.main()
        self.assertEqual(service.create_session.call_count, 2)
