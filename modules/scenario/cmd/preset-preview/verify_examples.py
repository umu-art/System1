"""Exercise the sample graphs against the running local preview server."""
import json
from copy import deepcopy
from urllib.error import HTTPError
from urllib.request import Request, urlopen
from uuid import uuid4

API = "http://127.0.0.1:18163"
SERVICE = "00000000-0000-0000-0000-000000000101"


def request(path, method="GET", body=None):
    data = None if body is None else json.dumps(body).encode()
    req = Request(API + path, data, {"Content-Type": "application/json"}, method=method)
    try:
        with urlopen(req, timeout=15) as response:
            return json.load(response)
    except HTTPError as exc:
        raise RuntimeError(exc.read().decode()) from exc


def exercise(scenario, answers=(), changes=None):
    blocks = deepcopy(scenario["blocks"])
    workflow, run = str(uuid4()), str(uuid4())
    blocks[0]["metadata"]["command"] = "/test_" + workflow[:8]
    for block in blocks:
        if block["id"] in (changes or {}):
            block["metadata"]["args"].update(changes[block["id"]])
        block["metadata"] = json.dumps(block["metadata"])
    request("/api/workflow-validator/workflow/" + workflow + "/graph", "PUT",
            {"serviceId": SERVICE, "blocks": blocks})
    engine = "/api/workflow-engine/run"
    state = request(engine, "POST", {"workflowId": workflow, "runId": run, "entryBlockId": "start"})
    for step, text in answers:
        assert (state.get("activePresetId"), state["status"]) == (step, "waiting_message"), state
        state = request(f"{engine}/{run}/events", "POST", {"eventId": str(uuid4()), "text": text})
    assert state["status"] == "completed", state
    return state["presetPorts"], state["presetResults"]


def verify(scenarios):
    def run(scenario, *args, **kwargs):
        return exercise(scenarios[scenario], *args, **kwargs)

    ports, data = run("print_order", [
        ("product", "X"), ("product", "А"), ("qty", "ноль"), ("qty", "49"),
        ("review", "изменить"), ("qty", "50"), ("review", "да"),
    ])
    assert data["price"] == {"total": 3600, "discount_percent": 10} and ports["review"] == "approved"
    ports, _ = run("print_order", [("product", "отмена")])
    assert ports == {"product": "canceled"}
    ports, _ = run("print_order", changes={"product": {"items": "[]"}})
    assert ports == {"product": "empty"}

    ports, data = run("partner_intake", [("form", "Тула"), ("form", "пропустить"), ("complete_form", "@test")])
    assert data["complete_form"]["answers"] == {"city": "Тула", "contact": "@test"}
    assert ports["check"] == "complete"

    ports, data = run("delivery")
    assert sorted(data["compare"]["differences"]) == sorted([
        "Зерно: заказ 12, факт 10", "Крышки: заказ 0, факт 20", "Сироп: заказ 4, факт 0"])
    assert data["report"]["count"] == 3
    ports, _ = run("delivery", changes={"compare": {"ordered": '{"x":3}', "received": '{"x":3}'}})
    assert ports == {"compare": "matched"}

    ports, data = run("fund")
    assert data["ledger"] == {"received": 800, "remaining": 800, "outstanding": ["Борис — 300 ₽", "Вера — 500 ₽"]}
    ports, _ = run("fund", changes={"ledger": {"paid": '{"Аня":500,"Борис":500,"Вера":500}'}})
    assert ports == {"ledger": "covered"}

    ports, data = run("procurement")
    assert [row["title"] for row in data["shortlist"]["items"]] == ["Печать буклетов"]
    ports, _ = run("procurement", changes={"shortlist": {"budget": 0}})
    assert ports == {"shortlist": "empty"}

    ports, data = run("study")
    assert data["check"]["correct"] == 1 and [r["id"] for r in data["check"]["skipped"]] == ["3"]
    assert [r["id"] for r in data["check"]["mistakes"]] == ["2"] and data["digest"]["count"] == 2
    ports, _ = run("study", changes={"plan": {"bank": '[]'}})
    assert ports["plan"] == "empty"
    ports, data = run("study", changes={"plan": {"bank": '[{"topic":"Дроби","title":"Деление"}]'}})
    assert ports["plan"] == "partial" and data["plan"]["uncovered"] == ["2"]
    ports, _ = run("study", changes={"check": {"answers": '{"1":"4","2":"6","3":"2"}'}})
    assert ports == {"check": "passed"}

    ports, data = run("requests", [("question", "нужен возврат")])
    assert ports["route"] == "routed" and data["route"]["matches"] == ["Платежи"]
    for text, port in [("возврат и доставка", "ambiguous"), ("вопрос", "unassigned")]:
        ports, _ = run("requests", [("question", text), ("manual", "Разберёмся")])
        assert ports["route"] == port and ports["manual"] == "replied"


if __name__ == "__main__":
    catalog = request("/preview/examples")
    verify({scenario["id"]: scenario for scenario in catalog["scenarios"]})
    print("Все семь сценариев и их альтернативные маршруты прошли проверку.")
