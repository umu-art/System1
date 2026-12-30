import hashlib
import json
from pathlib import Path

DIFFICULTIES = ("simple", "medium", "complex", "very_complex")
VARIANTS = ("synthetic", "humanlike", "both")
CONTINUATIONS = {
    "en": "Please finish the requested scenario. Independently resolve the remaining issues and verify it again.",
    "ru": "Доведи сценарий до рабочего состояния. Самостоятельно реши оставшиеся проблемы и проверь ещё раз.",
}


def read_prompts(path, *, full):
    raw = path.read_bytes()
    entries = json.loads(raw.decode("utf-8-sig"))
    if not isinstance(entries, list) or not entries:
        raise ValueError(f"{path}: expected a non-empty JSON array")
    prompts = {}
    for index, item in enumerate(entries, 1):
        if not isinstance(item, dict) or type(item.get("id")) is not int:
            raise ValueError(f"{path}: entry {index} needs an integer id")
        key = item["id"]
        if key in prompts:
            raise ValueError(f"{path}: duplicate id {key}")
        fields = ("task", "query", "language") if full else ("query",)
        for field in fields:
            if not isinstance(item.get(field), str) or not item[field].strip():
                raise ValueError(f"{path}: case {key} needs a non-empty {field}")
        if full and item.get("difficulty") not in DIFFICULTIES:
            raise ValueError(f"{path}: case {key} needs a difficulty from {DIFFICULTIES}")
        if "language" in item and item["language"] not in tuple(CONTINUATIONS):
            raise ValueError(f"{path}: case {key} needs a language from {tuple(CONTINUATIONS)}")
        prompts[key] = item
    return prompts, hashlib.sha256(raw).hexdigest()


def load_cases(dataset: Path, variant):
    if variant not in VARIANTS:
        raise ValueError(f"Unknown dataset variant: {variant}")
    source = dataset / "synthetic.json" if dataset.is_dir() else dataset
    cases, digest = read_prompts(source, full=True)
    hashes = {"synthetic": digest}
    if variant != "synthetic":
        alternative = source.with_name("humanlike.json")
        prompts, hashes["humanlike"] = read_prompts(alternative, full=False)
        missing, extra = cases.keys() - prompts.keys(), prompts.keys() - cases.keys()
        if missing or extra:
            raise ValueError(f"{alternative}: missing IDs {sorted(missing)}, unexpected IDs {sorted(extra)}")
    selected = []
    for key, case in cases.items():
        common = {**case, "reference_request": case["query"]}
        if variant in ("synthetic", "both"):
            selected.append({**common, "variant": "synthetic"})
        if variant in ("humanlike", "both"):
            prompt = prompts[key]
            selected.append({**common, "variant": "humanlike", "query": prompt["query"],
                             "language": prompt.get("language", case["language"])})
    return selected, hashes
