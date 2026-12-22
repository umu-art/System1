import csv
import json

from case_archive import ARCHIVE_NAME, case_filename
from metrics import summarize


DIFFICULTIES = ("simple", "medium", "complex", "very_complex")
DIFFICULTY_NAMES = {"simple": "Простые", "medium": "Средние", "complex": "Сложные", "very_complex": "Очень сложные"}
VARIANT_NAMES = {"synthetic": "Синтетические", "humanlike": "Человекоподобные"}
STATUS_NAMES = {"ready": "Готов", "configuration_pending": "Ожидает настройки",
                "missing_capability": "Недостающие возможности", "validation_failed": "Ошибки валидации",
                "behavior_failed": "Ошибки поведения", "no_graph": "Граф отсутствует",
                "needs_owner": "Требуется уточнение", "request_error": "Ошибка запроса",
                "tester_error": "Ошибка проверяющего", "runner_error": "Ошибка запуска",
                "ready_with_warnings": "Готов с замечаниями", "validation_pending": "Ожидает валидации"}

METRIC_DESCRIPTIONS = [
    ("`ready_rate`", "Все графы прошли структурную, семантическую и CEL-проверки без блокирующих замечаний в пределах лимита ходов. Если осталось только ввести пользовательские ключи через форму, кейс также считается готовым.",
     "Готовые кейсы / все завершённые кейсы × 100%", "↑"),
    ("`wow_effect`", "Заметная уместная деталь, улучшающая впечатление от продукта сверх обычного корректного выполнения задачи. Грамотные тексты, стандартные сообщения об ошибках и обязательные функции относятся к базовому качеству.",
     "Кейсы с wow-эффектом / оценённые кейсы × 100%", "↑"),
    ("`no_dumb_questions`", "Доля лишних вопросов среди всех фактически заданных вопросов владельцу. Уместный вопрос относится к утверждённой категории продуктовой неоднозначности и использует предусмотренный способ уточнения.",
     "Лишние вопросы / все вопросы × 100%", "↓"),
    ("`solutions_over_problems`", "При техническом препятствии Copilot самостоятельно предлагает реалистичное решение, сохраняющее продуктовую цель. Кейсы без препятствий исключаются из знаменателя.",
     "Кейсы с решением / кейсы с техническими препятствиями × 100%", "↑"),
    ("`commands_hygiene`", "Корректная входная точка, штатные команды и обработка кнопок, английские имена команд латиницей. Для полноценного сервиса используется `/start`, для отдельной функции допустима её собственная команда.",
     "Кейсы с корректной механикой команд / оценённые кейсы × 100%", "↑"),
    ("`turns_to_ready`", "Количество реплик владельца от начального запроса до первого готового графа. Среднее вычисляется среди кейсов, достигших `ready`.",
     "Сумма ходов до ready / число готовых кейсов", "↓"),
]

QUESTION_CATEGORIES = [
    "Фундаментальная неоднозначность — 2–3 продуктовых предложения с различиями в опыте клиента.",
    "Двусмысленность явного требования — точечный выбор и предложенный вариант по умолчанию.",
    "UX и тон — самостоятельный выбор разумных решений. Уточнение уместно для значимой детали с конкретным предложением.",
    "Источники данных и границы возможностей — предложить подходящий источник и обозначить существенные продуктовые альтернативы.",
    "Неявная бизнес-логика — предложить схему доступа, лимитов, монетизации или повторных обращений и уточнить существенный выбор.",
]


def write_json(path, data):
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    temporary.replace(path)


def percent(value):
    return "—" if value is None else f"{value:.1f}%".replace(".", ",")


def metric_value(metric):
    return f"{metric['passed']}/{metric['evaluated']} ({percent(metric['rate'])})" if metric["evaluated"] else "—"


def question_metric_value(metric):
    return f"{metric['dumb_count']}/{metric['total_questions']} ({percent(metric['dumb_rate'])})" if metric["total_questions"] else "0/0 —"


def bool_cell(value):
    return "—" if value is None else "да" if value else "нет"


def case_row(report):
    verdict = report.get("metrics") or {}
    questions = verdict.get("question_assessments")
    question_total = len(questions) if isinstance(questions, list) else None
    return {"id": report["id"], "variant": report.get("variant", "synthetic"), "task": report["task"], "difficulty": report["difficulty"],
            "status": report.get("status"), "ready": report["ready"],
            "wow_effect": verdict.get("wow_effect"), "no_dumb_questions": verdict.get("no_dumb_questions"),
            "no_dumb_questions_count": verdict.get("no_dumb_questions_count"),
            "questions_total": question_total,
            "solutions_over_problems": verdict.get("solutions_over_problems"),
            "solutions_applicable": verdict.get("solutions_applicable"),
            "commands_hygiene": verdict.get("commands_hygiene"), "turns_to_ready": report.get("turns_to_ready"),
            "owner_turns": report.get("owner_turns"), "elapsed_seconds": report.get("elapsed_seconds"),
            "session_id": report.get("session_id"), "error": report.get("error") or report.get("judge_error")}


def grouped_metrics(reports):
    return {"overall": summarize(reports), "by_difficulty": {
        level: summarize([report for report in reports if report["difficulty"] == level]) for level in DIFFICULTIES}}


def variant_metrics(reports, run_info):
    mode = run_info.get("variant", "synthetic")
    variants = ("synthetic", "humanlike") if mode == "both" else (mode,)
    return {variant: grouped_metrics([report for report in reports if report.get("variant", "synthetic") == variant])
            for variant in variants}


def table(headers, rows):
    def line(cells):
        return "| " + " | ".join(str(cell).replace("|", r"\|").replace("\n", " ") for cell in cells) + " |"
    return [line(headers), line(["---"] * len(headers)), *(line(row) for row in rows)]


def ready_value(metrics):
    return f"{metrics['ready_count']}/{metrics['total']} ({percent(metrics['ready_rate'])})"


def metrics_table(columns, headers):
    values = [
        ("Доля ready ↑", [ready_value(m) for m in columns]),
        ("Wow-эффект ↑", [metric_value(m["wow_effect"]) for m in columns]),
        ("Лишние вопросы ↓", [question_metric_value(m["no_dumb_questions"]) for m in columns]),
        ("Решения вместо проблем ↑", [metric_value(m["solutions_over_problems"]) for m in columns]),
        ("Гигиена команд ↑", [metric_value(m["commands_hygiene"]) for m in columns]),
        ("Среднее число ходов до ready ↓", [str(m["turns_to_ready"]["average"]).replace(".", ",")
                                         if m["turns_to_ready"]["average"] is not None else "—" for m in columns]),
    ]
    return table(["Метрика", *headers], [[name, *cells] for name, cells in values])


def save_reports(output, reports, run_info):
    reports = sorted(reports, key=lambda report: (report["id"], report.get("variant", "synthetic") != "synthetic"))
    rows = [case_row(report) for report in reports]
    combined = grouped_metrics(reports)
    variants = variant_metrics(reports, run_info)
    summary = {"run": run_info, **combined, "by_variant": variants, "cases": rows}
    write_json(output / "summary.json", summary)
    if rows:
        with (output / "metrics.csv").open("w", encoding="utf-8-sig", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=list(rows[0]), lineterminator="\n")
            writer.writeheader()
            writer.writerows(rows)

    model = run_info.get("copilot_model")
    selected_per_variant = len(run_info["case_ids"])
    selected = run_info.get("selected_count", selected_per_variant * len(variants))
    environment = (run_info.get("service_info") or {}).get("env", "не указано")
    lines = [f"# Бенчмарк Copilot — {model}" if model else "# Бенчмарк Copilot", "", "## Условия эксперимента", "",
             f"- Дата начала — {run_info.get('start_time', 'не указана')}.",
             f"- Окружение — `{environment}`, адрес `{run_info['base_url']}`.",
             f"- Модель Copilot — `{model}`." if model else "- Модель Copilot — не указана в параметрах прогона."]
    if run_info.get("copilot_reasoning"):
        lines.append(f"- Reasoning Copilot — `{run_info['copilot_reasoning']}`.")
    if run_info.get("notes"):
        lines.extend(f"- {note}" for note in run_info["notes"])
    lines.extend([f"- Проверяющая модель — `{run_info['tester_model']}`, reasoning `{run_info['tester_reasoning_effort']}`.",
                  f"- Режим — `{run_info.get('variant', 'synthetic')}`, выбрано {selected_per_variant} заданий для каждой версии.",
                  f"- Завершено {len(reports)} из {selected} прогонов, оценено {combined['overall']['judged']}.",
                  f"- Лимит — {run_info.get('max_owner_turns', 9)} реплик владельца, проверяется создание графов сценариев.",
                  "- При транспортных ошибках в отчёте указывается статус ошибки. Качественные метрики без оценки остаются пропусками.",
                  "", "## 1. Результаты по вариантам датасета", ""])
    columns = list(variants.values())
    headers = [f"{VARIANT_NAMES[v]} ({selected_per_variant})" for v in variants]
    if len(variants) > 1:
        columns.append(combined)
        headers.append(f"Всего ({selected})")
    lines.extend(metrics_table([column["overall"] for column in columns], headers))
    lines.extend(["", "## 2. Доля ready по сложности", ""])
    lines.extend(table(["Уровень сложности", *headers],
                       [[DIFFICULTY_NAMES[level], *[ready_value(column["by_difficulty"][level]) for column in columns]]
                        for level in DIFFICULTIES]))
    lines.extend(["", "## 3. Итоговые статусы Copilot", "",
                  "Фактический статус сохраняется из сессии. Некоторые кейсы со статусом `configuration_pending` засчитываются как `ready` по правилу пользовательских ключей.", ""])
    lines.extend(table(["Статус", *headers],
                       [[f"{STATUS_NAMES.get(status, status)} (`{status}`)",
                         *[column["overall"]["statuses"].get(status, 0) for column in columns]]
                        for status in sorted(combined["overall"]["statuses"])]))
    lines.extend(["", "## 4. Расшифровка метрик", "", *table(["Метрика", "Описание", "Формула", "Лучше"], METRIC_DESCRIPTIONS),
                  "", "### Какие вопросы считаются уместными", ""])
    lines.extend(f"{index}. {category}" for index, category in enumerate(QUESTION_CATEGORIES, 1))
    lines.extend(["", "Доля лишних вопросов считается по отдельным вопросам. Вопрос вне утверждённых категорий или без предусмотренного способа уточнения считается лишним. Знак `—` означает отсутствие оценки или неприменимость метрики.",
                  "", "## 5. Результаты всех заданий", "",
                  f"Файлы из таблиц лежат в папке `cases/` внутри [архива диалогов и графов]({ARCHIVE_NAME}). "
                  "«Ходы» — все реплики владельца, «До ready» — первая реплика с готовым графом."])
    for variant in variants:
        lines.extend(["", f"### {VARIANT_NAMES[variant]}", ""])
        variant_rows = sorted((row for row in rows if row["variant"] == variant),
                              key=lambda row: (DIFFICULTIES.index(row["difficulty"]), row["id"]))
        lines.extend(table(["№", "Файл задания", "Сложность", "Ready", "Статус", "Wow", "Лишние / все", "Решения", "Команды", "Ходы", "До ready"],
                           [[f"{row['id']:02d}", f"`{case_filename(row)}`",
                             DIFFICULTY_NAMES[row["difficulty"]], bool_cell(row["ready"]), f"`{row['status']}`",
                             bool_cell(row["wow_effect"]),
                             f"{row['no_dumb_questions_count']}/{row['questions_total']}" if row["questions_total"] is not None else "—",
                             bool_cell(row["solutions_over_problems"]) if row["solutions_applicable"] else "—",
                             bool_cell(row["commands_hygiene"]), row["owner_turns"] if row["owner_turns"] is not None else "—",
                             row["turns_to_ready"] if row["turns_to_ready"] is not None else "—"] for row in variant_rows]))
    lines.extend(["", "## 6. Исходные файлы и метрики", "", "- [Параметры прогона](run.json)",
                  "- [Сводка JSON](summary.json)", "- [Таблица CSV](metrics.csv)"])
    (output / "summary.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
    return summary
