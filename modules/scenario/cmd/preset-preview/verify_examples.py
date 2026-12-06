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
        assert state["status"] == "waiting_message" and state["blockId"].startswith(step + "/"), state
        state = request(f"{engine}/{run}/events", "POST", {"eventId": str(uuid4()), "text": text})
    assert state["status"] == "completed", state
    assert set(state) == {"runId", "workflowId", "status"}, state
    messages = request(f"/preview/runs/{run}/messages")
    return messages[-1]["blockId"], messages[-1]["text"]


def verify(scenarios):
    def run(scenario, *args, **kwargs):
        return exercise(scenarios[scenario], *args, **kwargs)

    assert run("print_order", [
        ("product", "X"), ("product", "А"), ("qty", "ноль"), ("qty", "49"),
        ("review", "изменить"), ("qty", "50"), ("review", "да"),
    ]) == ("done", "Заказ согласован на 3600 ₽.")
    assert run("print_order", [("product", "отмена")])[0] == "stop"
    assert run("print_order", changes={"product": {"items": "[]"}})[0] == "sold"

    assert run("partner_intake", [("form", "Тула"), ("form", "пропустить"), ("complete_form", "@test")]) == (
        "done", "Заявка из города Тула принята. Контакт: @test.")
    last, text = run("delivery")
    assert last == "send"
    assert set(text.splitlines()[1:]) == {
        "• Зерно: заказ 12, факт 10", "• Крышки: заказ 0, факт 20", "• Сироп: заказ 4, факт 0"}
    assert run("delivery", changes={"compare": {"ordered": '{"x":3}', "received": '{"x":3}'}})[0] == "clean"

    last, text = run("fund")
    assert last == "send" and text.splitlines() == ["Осталось собрать 800 ₽", "• Борис — 300 ₽", "• Вера — 500 ₽"]
    assert run("fund", changes={"ledger": {"paid": '{"Аня":500,"Борис":500,"Вера":500}'}})[0] == "done"

    last, text = run("procurement")
    assert last == "send" and text.splitlines()[1:] == ["• Печать буклетов — 90000 ₽, до 2027-01-20"]
    assert run("procurement", changes={"shortlist": {"budget": 0}})[0] == "none"

    last, text = run("study")
    assert last == "send" and set(text.splitlines()[1:]) == {
        "• Дроби — Сложение дробей", "• Площади — Площадь треугольника"}
    assert run("study", changes={"plan": {"bank": '[]'}})[0] == "manual"
    last, text = run("study", changes={"plan": {"bank": '[{"topic":"Дроби","title":"Деление"}]'}})
    assert last == "partial" and '["2"]' in text
    assert run("study", changes={"check": {"answers": '{"1":"4","2":"6","3":"2"}'}})[0] == "done"

    assert run("requests", [("question", "нужен возврат")]) == ("done", "Выбрана очередь «Платежи».")
    for text in ["возврат и доставка", "вопрос"]:
        assert run("requests", [("question", text), ("manual", "Разберёмся")]) == ("reply", "Разберёмся")


if __name__ == "__main__":
    catalog = request("/preview/examples")
    verify({scenario["id"]: scenario for scenario in catalog["scenarios"]})
    print("Все семь сценариев и их альтернативные маршруты прошли проверку.")
