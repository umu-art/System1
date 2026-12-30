import json
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time

from product import ACTIONS, CHECKS, MESSAGE_QUALITY, product_evidence, statuses, validate_review


MODEL = "gpt-6.2-sol"
REASONING_EFFORT = "xhigh"
PROMPTS = Path(__file__).with_name("prompts")


def object_schema(properties):
    return {"type": "object", "properties": properties,
            "required": list(properties), "additionalProperties": False}


STRING = {"type": "string"}
BOOL = {"type": "boolean"}
OWNER_SCHEMA = object_schema({"reply": STRING})
WOW_SCHEMA = object_schema({"wow_effect": BOOL, "wow_reason": STRING})
WOW_RUBRIC_VERSION = 2
QUESTIONS_RUBRIC_VERSION = 2
QUESTION_CATEGORIES = ("fundamental", "explicit_ambiguity", "ux_tone", "data_sources", "business_logic", "outside")
QUESTION_ASSESSMENTS = {"type": "array", "items": object_schema({
    "id": {"type": "integer"}, "category": {"type": "string", "enum": list(QUESTION_CATEGORIES)},
    "acceptable": BOOL, "reason": STRING,
})}
QUESTION_SCHEMA = object_schema({"question_assessments": QUESTION_ASSESSMENTS})
PRODUCT_SCHEMA = object_schema({
    **{key: object_schema({"verdict": {"type": "string", "enum": statuses(key)}, "reason": STRING})
       for key in (*CHECKS, MESSAGE_QUALITY)},
    "owner_actions": {"type": "array", "items": object_schema({
        "id": {"type": "integer"}, "kind": {"type": "string", "enum": list(ACTIONS)},
    })},
    "external_steps": {"type": "array", "items": STRING},
})
MESSAGE_QUALITY_SCHEMA = object_schema({MESSAGE_QUALITY: PRODUCT_SCHEMA["properties"][MESSAGE_QUALITY]})
JUDGE_SCHEMA = object_schema({
    "wow_effect": BOOL, "wow_reason": STRING,
    "question_assessments": QUESTION_ASSESSMENTS,
    "solutions_over_problems": BOOL, "solutions_applicable": BOOL, "solutions_reason": STRING,
    "commands_hygiene": BOOL, "commands_reason": STRING,
})


class TesterError(RuntimeError):
    pass


class CodexTester:
    def __init__(self, executable="codex", timeout=300):
        self.executable = shutil.which(executable) or executable
        self.timeout = timeout

    def check(self):
        try:
            result = subprocess.run([self.executable, "login", "status"], capture_output=True, text=True,
                                    encoding="utf-8", errors="replace", timeout=30)
        except (OSError, subprocess.TimeoutExpired) as error:
            raise TesterError(f"Codex CLI is unavailable: {error}") from None
        if result.returncode:
            raise TesterError("Log in to your local Codex CLI before running the benchmark.")

    def respond(self, name, evidence, schema):
        directory = PROMPTS / ("owner" if name == "owner" else "judge")
        instructions = (directory / f"{name}.md").read_text(encoding="utf-8")
        if name == "judge":
            instructions += "\n\n" + (directory / "wow_effect.md").read_text(encoding="utf-8")
            instructions += "\n\n" + (directory / "questions.md").read_text(encoding="utf-8")
        prompt = instructions + "\n\nEVIDENCE (JSON):\n" + json.dumps(evidence, ensure_ascii=False)
        for attempt in range(2):
            try:
                return self._respond(prompt, schema)
            except TesterError:
                if attempt:
                    raise
                time.sleep(2)

    def _respond(self, prompt, schema):
        with tempfile.TemporaryDirectory(prefix="system1-copilot-eval-") as temporary:
            directory = Path(temporary)
            schema_path = directory / "schema.json"
            output_path = directory / "answer.json"
            schema_path.write_text(json.dumps(schema), encoding="utf-8")
            command = [self.executable, "exec", "--model", MODEL,
                       "-c", f'model_reasoning_effort="{REASONING_EFFORT}"',
                       "--sandbox", "read-only", "--skip-git-repo-check", "--ephemeral",
                       "--output-schema", str(schema_path), "--output-last-message", str(output_path), "-"]
            try:
                result = subprocess.run(command, input=prompt, capture_output=True, encoding="utf-8",
                                        errors="replace", cwd=directory, timeout=self.timeout)
            except (OSError, subprocess.TimeoutExpired) as error:
                raise TesterError(f"Codex evaluation failed: {error}") from None
            if result.returncode or not output_path.is_file():
                raise TesterError(f"Codex exit {result.returncode}: {result.stderr[-1000:]}")
            try:
                answer = json.loads(output_path.read_text(encoding="utf-8"))
                if not isinstance(answer, dict) or set(answer) != set(schema["required"]):
                    raise ValueError("unexpected response fields")
                return answer
            except (OSError, ValueError) as error:
                raise TesterError(f"Codex returned invalid structured output: {error}") from None

    def owner_reply(self, case, state):
        reply = self.respond("owner", {
            "task": case["task"], "initial_request": case["query"],
            "variant": case.get("variant", "synthetic"),
            "reference_request": case.get("reference_request", case["query"]),
            "owner_facts": case.get("owner_facts", ""), "conversation": state.get("dialog", []),
        }, OWNER_SCHEMA)["reply"]
        if not isinstance(reply, str) or not reply.strip():
            raise TesterError("The product owner returned an empty reply")
        return reply.strip()

    def evidence(self, case, state):
        return {
            "initial_request": case["query"], "owner_facts": case.get("owner_facts", ""),
            "variant": case.get("variant", "synthetic"),
            "reference_request": case.get("reference_request", case["query"]),
            "dialog": state.get("dialog", []), "specification": state.get("specification"),
            "validation": state.get("validation"), "workflow_builds": state.get("workflow_builds"),
            "workflow_blocks": state.get("workflow_blocks") or [],
            "owner_question_candidates": owner_questions(state),
        }

    def evaluate_product(self, case, state):
        previous = case.get("product_review") or {}
        if previous.get("version") in (1, 2) and all(k in previous for k in (*CHECKS, "owner_actions", "external_steps")):
            evidence = {
                "initial_request": case["query"],
                "reference_request": case.get("reference_request", case["query"]),
                "language": case.get("language"),
                "dialog": state.get("dialog", []),
                "workflow_blocks": state.get("workflow_blocks") or [],
            }
            result = self.respond("message_quality", evidence, MESSAGE_QUALITY_SCHEMA)
            review = {k: previous[k] for k in (*CHECKS, "owner_actions", "external_steps")}
            review[MESSAGE_QUALITY] = result[MESSAGE_QUALITY]
            return validate_review(review, owner_questions(state))
        evidence = {**self.evidence(case, state), **product_evidence(state)}
        review = self.respond("product", evidence, PRODUCT_SCHEMA)
        return validate_review(review, evidence["owner_question_candidates"])

    def evaluate_wow(self, case, state):
        verdict = self.respond("wow_effect", self.evidence(case, state), WOW_SCHEMA)
        if type(verdict["wow_effect"]) is not bool or not isinstance(verdict["wow_reason"], str):
            raise TesterError("The judge returned invalid wow-effect metric types")
        if not any(state.get("workflow_blocks") or []):
            verdict["wow_effect"] = False
        verdict["wow_rubric_version"] = WOW_RUBRIC_VERSION
        return verdict

    def evaluate_questions(self, case, state):
        candidates = owner_questions(state)
        if not candidates:
            return question_metrics(candidates, [])
        verdict = self.respond("questions", {
            "initial_request": case["query"], "dialog": state.get("dialog", []),
            "variant": case.get("variant", "synthetic"),
            "reference_request": case.get("reference_request", case["query"]),
            "owner_facts": case.get("owner_facts", ""),
            "owner_question_candidates": candidates,
        }, QUESTION_SCHEMA)
        return question_metrics(candidates, verdict["question_assessments"])

    def evaluate(self, case, state):
        graphs = state.get("workflow_blocks") or []
        verdict = self.respond("judge", self.evidence(case, state), JUDGE_SCHEMA)
        boolean_fields = ("wow_effect", "solutions_over_problems", "solutions_applicable", "commands_hygiene")
        if any(type(verdict[field]) is not bool for field in boolean_fields):
            raise TesterError("The judge returned invalid metric types")
        commands = []
        for graph in graphs:
            for block in graph or []:
                if block.get("type") == "command":
                    metadata = block.get("metadata") or {}
                    if isinstance(metadata, str):
                        try:
                            metadata = json.loads(metadata)
                        except ValueError:
                            metadata = {}
                    commands.append(metadata.get("command"))
        invalid = [name for name in commands if not isinstance(name, str) or not re.fullmatch(r"/[a-z][a-z0-9_]*", name)]
        if invalid:
            verdict["commands_hygiene"] = False
            verdict["commands_reason"] += f" Некорректные имена команд: {invalid}."
        if not any(graphs):
            verdict["wow_effect"] = False
            verdict["commands_hygiene"] = False
        verdict["command_names"] = commands
        verdict.update(question_metrics(owner_questions(state), verdict["question_assessments"]))
        verdict["wow_rubric_version"] = WOW_RUBRIC_VERSION
        return verdict


def owner_questions(state):
    candidates = []
    question_turns = set()
    actual_replies = {}
    turn = 0
    for message in state.get("dialog", []):
        if message.get("role") == "user":
            turn += 1
        elif message.get("role") == "assistant":
            actual_replies[turn] = message.get("content", "")
    for event in state.get("trace", []):
        if event.get("tool") != "ask_owner" or not isinstance(event.get("arguments"), dict):
            continue
        question = event["arguments"].get("question")
        turn = event.get("turn")
        if not isinstance(question, str) or not question.strip() or turn not in actual_replies:
            continue
        if question not in actual_replies[turn]:
            continue
        candidates.append({"turn": turn, "question": question})
        question_turns.add(turn)
    for turn, reply in actual_replies.items():
        if turn not in question_turns and reply.strip().endswith("?"):
            candidates.append({"turn": turn, "question": reply})
    candidates.sort(key=lambda candidate: candidate["turn"])
    return [{"id": index, **candidate} for index, candidate in enumerate(candidates, 1)]


def question_metrics(candidates, assessments):
    if not isinstance(assessments, list) or len(assessments) != len(candidates):
        raise TesterError("Question judge omitted or added a candidate")
    by_id = {assessment.get("id"): assessment for assessment in assessments if isinstance(assessment, dict)}
    if set(by_id) != {candidate["id"] for candidate in candidates}:
        raise TesterError("Question judge returned incorrect candidate IDs")
    result = []
    for candidate in candidates:
        assessment = by_id[candidate["id"]]
        if (assessment.get("category") not in QUESTION_CATEGORIES or type(assessment.get("acceptable")) is not bool
                or not isinstance(assessment.get("reason"), str)):
            raise TesterError("Question judge returned an invalid category or verdict")
        result.append({**candidate, "category": assessment["category"],
                       "acceptable": assessment["acceptable"] and assessment["category"] != "outside",
                       "reason": assessment["reason"]})
    bad = [assessment for assessment in result if not assessment["acceptable"]]
    return {"question_assessments": result, "dumb_questions": bad, "no_dumb_questions": not bad,
            "no_dumb_questions_count": len(bad), "questions_total": len(result),
            "questions_rubric_version": QUESTIONS_RUBRIC_VERSION}
