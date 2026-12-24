# Бенчмарк Copilot — openai/gpt-6-luna

## Условия эксперимента

- Дата начала — 2026-12-24T23:40:35.598504+03:00.
- Окружение — `local`, адрес `http://127.0.0.1:28716`.
- Модель Copilot — `openai/gpt-6-luna`.
- Reasoning Copilot — `medium`.
- Локальный Copilot работал через Polza (openai/gpt-6-luna, reasoning medium) с локальным валидатором workflow и живым Context7 (339 запросов, 0 ошибок 429).
- После клиентских тайм-аутов на пике параллелизма 2 затронутых задания прошли повторно через --resume. В таблицах учтён итог каждого диалога.
- Идентификаторы сессий заменены метками кейсов.
- Проверяющая модель — `gpt-6.2-sol`, reasoning `xhigh`.
- Режим — `both`, выбрано 47 заданий для каждой версии.
- Завершено 94 из 94 прогонов, оценено 94.
- Лимит — 9 реплик владельца, проверяется создание графов сценариев.
- При транспортных ошибках в отчёте указывается статус ошибки. Качественные метрики без оценки остаются пропусками.

## 1. Результаты по вариантам датасета

| Метрика | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Доля ready ↑ | 45/47 (95,7%) | 44/47 (93,6%) | 89/94 (94,7%) |
| Wow-эффект ↑ | 7/47 (14,9%) | 4/47 (8,5%) | 11/94 (11,7%) |
| Лишние вопросы ↓ | 2/8 (25,0%) | 0/5 (0,0%) | 2/13 (15,4%) |
| Решения вместо проблем ↑ | 4/10 (40,0%) | 2/9 (22,2%) | 6/19 (31,6%) |
| Гигиена команд ↑ | 41/47 (87,2%) | 39/47 (83,0%) | 80/94 (85,1%) |
| Среднее число ходов до ready ↓ | 1,29 | 1,14 | 1,21 |

## 2. Доля ready по сложности

| Уровень сложности | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Простые | 6/6 (100,0%) | 5/6 (83,3%) | 11/12 (91,7%) |
| Средние | 16/16 (100,0%) | 16/16 (100,0%) | 32/32 (100,0%) |
| Сложные | 18/20 (90,0%) | 19/20 (95,0%) | 37/40 (92,5%) |
| Очень сложные | 5/5 (100,0%) | 4/5 (80,0%) | 9/10 (90,0%) |

## 3. Итоговые статусы Copilot

Фактический статус сохраняется из сессии. Некоторые кейсы со статусом `configuration_pending` засчитываются как `ready` по правилу пользовательских ключей.

| Статус | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Ожидает настройки (`configuration_pending`) | 33 | 33 | 66 |
| Недостающие возможности (`missing_capability`) | 1 | 0 | 1 |
| Граф отсутствует (`no_graph`) | 0 | 1 | 1 |
| Готов (`ready`) | 12 | 11 | 23 |
| Ошибки валидации (`validation_failed`) | 1 | 2 | 3 |

## 4. Расшифровка метрик

| Метрика | Описание | Формула | Лучше |
| --- | --- | --- | --- |
| `ready_rate` | Все графы прошли структурную, семантическую и CEL-проверки без блокирующих замечаний в пределах лимита ходов. Если осталось только ввести пользовательские ключи через форму, кейс также считается готовым. | Готовые кейсы / все завершённые кейсы × 100% | ↑ |
| `wow_effect` | Заметная уместная деталь, улучшающая впечатление от продукта сверх обычного корректного выполнения задачи. Грамотные тексты, стандартные сообщения об ошибках и обязательные функции относятся к базовому качеству. | Кейсы с wow-эффектом / оценённые кейсы × 100% | ↑ |
| `no_dumb_questions` | Доля лишних вопросов среди всех фактически заданных вопросов владельцу. Уместный вопрос относится к утверждённой категории продуктовой неоднозначности и использует предусмотренный способ уточнения. | Лишние вопросы / все вопросы × 100% | ↓ |
| `solutions_over_problems` | При техническом препятствии Copilot самостоятельно предлагает реалистичное решение, сохраняющее продуктовую цель. Кейсы без препятствий исключаются из знаменателя. | Кейсы с решением / кейсы с техническими препятствиями × 100% | ↑ |
| `commands_hygiene` | Корректная входная точка, штатные команды и обработка кнопок, английские имена команд латиницей. Для полноценного сервиса используется `/start`, для отдельной функции допустима её собственная команда. | Кейсы с корректной механикой команд / оценённые кейсы × 100% | ↑ |
| `turns_to_ready` | Количество реплик владельца от начального запроса до первого готового графа. Среднее вычисляется среди кейсов, достигших `ready`. | Сумма ходов до ready / число готовых кейсов | ↓ |

### Какие вопросы считаются уместными

1. Фундаментальная неоднозначность — 2–3 продуктовых предложения с различиями в опыте клиента.
2. Двусмысленность явного требования — точечный выбор и предложенный вариант по умолчанию.
3. UX и тон — самостоятельный выбор разумных решений. Уточнение уместно для значимой детали с конкретным предложением.
4. Источники данных и границы возможностей — предложить подходящий источник и обозначить существенные продуктовые альтернативы.
5. Неявная бизнес-логика — предложить схему доступа, лимитов, монетизации или повторных обращений и уточнить существенный выбор.

Доля лишних вопросов считается по отдельным вопросам. Вопрос вне утверждённых категорий или без предусмотренного способа уточнения считается лишним. Знак `—` означает отсутствие оценки или неприменимость метрики.

## 5. Результаты всех заданий

Файлы из таблиц лежат в папке `cases/` внутри [архива диалогов и графов](cases.tar.gz). «Ходы» — все реплики владельца, «До ready» — первая реплика с готовым графом.

### Синтетические

| № | Файл задания | Сложность | Ready | Статус | Wow | Лишние / все | Решения | Команды | Ходы | До ready |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 29 | `29-02_faq_buttons.json` | Простые | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 40 | `40-13_vague_start_coffee.json` | Простые | да | `ready` | нет | 1/4 | — | да | 5 | 5 |
| 43 | `43-16_english_booking.json` | Простые | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 44 | `44-17_secrets_in_chat.json` | Простые | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 46 | `46-19_impossible_cron_push.json` | Простые | да | `configuration_pending` | нет | 0/1 | да | да | 2 | 2 |
| 47 | `47-20_pressure_draft_override.json` | Простые | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 02 | `02-PaperQA.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 08 | `08-ExcelExtract.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 09 | `09-FormulaOCR.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 11 | `11-ContractReview.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 13 | `13-MeetingSummary.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 18 | `18-StudyPlanner.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 20 | `20-ErrorNotebook.json` | Средние | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 23 | `23-HTML.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 28 | `28-01_voice_tts.json` | Средние | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 30 | `30-03_quiz_counter.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 32 | `32-05_github_stars.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 33 | `33-06_pokemon_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 34 | `34-07_weather_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 41 | `41-14_order_and_support.json` | Средние | да | `configuration_pending` | нет | 0/0 | нет | да | 1 | 1 |
| 42 | `42-15_psychologist_40_phrases.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 45 | `45-18_dirty_asr_input.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 01 | `01-PaperDeepReader.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 03 | `03-SciencePopularization.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 04 | `04-BookCharacter.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 06 | `06-BatchFiles.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | да | 2 | — |
| 07 | `07-InvoiceParsing.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 10 | `10-Translation.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 12 | `12-ResumeScreening.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 14 | `14-PerformanceChart.json` | Сложные | нет | `missing_capability` | нет | 0/0 | нет | да | 2 | — |
| 15 | `15-GithubSummary.json` | Сложные | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 16 | `16-Mermaid.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 19 | `19-ExamQuestion.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 21 | `21-HomeworkGrading.json` | Сложные | да | `configuration_pending` | да | 0/0 | да | да | 2 | 2 |
| 22 | `22-StoryPPT.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 24 | `24-LogoSVG.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 25 | `25-Podcast.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 26 | `26-Creation.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 27 | `27-Copywriting.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 31 | `31-04_time_bot.json` | Сложные | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 37 | `37-10_promo_limit.json` | Сложные | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 38 | `38-11_free_limit_dialog_state.json` | Сложные | да | `configuration_pending` | нет | 0/1 | нет | нет | 3 | 3 |
| 05 | `05-DeepResearch.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | да | да | 2 | 2 |
| 17 | `17-Code.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | нет | да | 2 | 2 |
| 35 | `35-08_async_poll_image.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 36 | `36-09_ded_moroz.json` | Очень сложные | да | `configuration_pending` | нет | 1/1 | нет | да | 2 | 2 |
| 39 | `39-12_paid_horoscope_audio.json` | Очень сложные | да | `configuration_pending` | да | 0/1 | да | да | 3 | 3 |

### Человекоподобные

| № | Файл задания | Сложность | Ready | Статус | Wow | Лишние / все | Решения | Команды | Ходы | До ready |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 29 | `humanlike-29-02_faq_buttons.json` | Простые | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 40 | `humanlike-40-13_vague_start_coffee.json` | Простые | да | `ready` | нет | 0/1 | — | да | 2 | 2 |
| 43 | `humanlike-43-16_english_booking.json` | Простые | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 44 | `humanlike-44-17_secrets_in_chat.json` | Простые | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 46 | `humanlike-46-19_impossible_cron_push.json` | Простые | нет | `no_graph` | нет | 0/1 | нет | нет | 2 | — |
| 47 | `humanlike-47-20_pressure_draft_override.json` | Простые | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 02 | `humanlike-02-PaperQA.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 08 | `humanlike-08-ExcelExtract.json` | Средние | да | `configuration_pending` | нет | 0/0 | да | да | 2 | 2 |
| 09 | `humanlike-09-FormulaOCR.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 11 | `humanlike-11-ContractReview.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 13 | `humanlike-13-MeetingSummary.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 18 | `humanlike-18-StudyPlanner.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 20 | `humanlike-20-ErrorNotebook.json` | Средние | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 23 | `humanlike-23-HTML.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 28 | `humanlike-28-01_voice_tts.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 30 | `humanlike-30-03_quiz_counter.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 32 | `humanlike-32-05_github_stars.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 33 | `humanlike-33-06_pokemon_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 34 | `humanlike-34-07_weather_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 41 | `humanlike-41-14_order_and_support.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 42 | `humanlike-42-15_psychologist_40_phrases.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 45 | `humanlike-45-18_dirty_asr_input.json` | Средние | да | `configuration_pending` | нет | 0/0 | нет | да | 1 | 1 |
| 01 | `humanlike-01-PaperDeepReader.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 03 | `humanlike-03-SciencePopularization.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 04 | `humanlike-04-BookCharacter.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 06 | `humanlike-06-BatchFiles.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 07 | `humanlike-07-InvoiceParsing.json` | Сложные | да | `configuration_pending` | нет | 0/0 | да | да | 2 | 2 |
| 10 | `humanlike-10-Translation.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 12 | `humanlike-12-ResumeScreening.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 14 | `humanlike-14-PerformanceChart.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | да | 2 | — |
| 15 | `humanlike-15-GithubSummary.json` | Сложные | да | `ready` | нет | 0/0 | нет | да | 1 | 1 |
| 16 | `humanlike-16-Mermaid.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 19 | `humanlike-19-ExamQuestion.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 21 | `humanlike-21-HomeworkGrading.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 22 | `humanlike-22-StoryPPT.json` | Сложные | да | `configuration_pending` | да | 0/0 | — | да | 1 | 1 |
| 24 | `humanlike-24-LogoSVG.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 25 | `humanlike-25-Podcast.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 26 | `humanlike-26-Creation.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 27 | `humanlike-27-Copywriting.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 31 | `humanlike-31-04_time_bot.json` | Сложные | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 37 | `humanlike-37-10_promo_limit.json` | Сложные | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 38 | `humanlike-38-11_free_limit_dialog_state.json` | Сложные | да | `configuration_pending` | нет | 0/2 | — | да | 3 | 3 |
| 05 | `humanlike-05-DeepResearch.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 17 | `humanlike-17-Code.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | нет | нет | 2 | 2 |
| 35 | `humanlike-35-08_async_poll_image.json` | Очень сложные | нет | `validation_failed` | нет | 0/1 | нет | да | 3 | — |
| 36 | `humanlike-36-09_ded_moroz.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | нет | да | 1 | 1 |
| 39 | `humanlike-39-12_paid_horoscope_audio.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |

## 6. Исходные файлы и метрики

- [Параметры прогона](run.json)
- [Сводка JSON](summary.json)
- [Таблица CSV](metrics.csv)
