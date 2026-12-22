# Бенчмарк Copilot — deepseek/deepseek-v4.1-flash

## Условия эксперимента

- Дата начала — 2026-12-19T03:39:31.793920+03:00.
- Окружение — `local`, адрес `http://127.0.0.1:28712`.
- Модель Copilot — `deepseek/deepseek-v4.1-flash`.
- Reasoning Copilot — `medium`.
- Локальный Copilot работал через Polza с локальным валидатором workflow.
- После сбоев связи затронутые задания прошли повторно. В таблицах учтён итог каждого диалога.
- Идентификаторы сессий заменены метками кейсов. Хеши относятся к версиям датасетов на момент запуска, до добавления поля `language`.
- Проверяющая модель — `gpt-6.2-sol`, reasoning `xhigh`.
- Режим — `both`, выбрано 47 заданий для каждой версии.
- Завершено 94 из 94 прогонов, оценено 94.
- Лимит — 9 реплик владельца, проверяется создание графов сценариев.
- При транспортных ошибках в отчёте указывается статус ошибки. Качественные метрики без оценки остаются пропусками.

## 1. Результаты по вариантам датасета

| Метрика | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Доля ready ↑ | 29/47 (61,7%) | 29/47 (61,7%) | 58/94 (61,7%) |
| Wow-эффект ↑ | 0/47 (0,0%) | 0/47 (0,0%) | 0/94 (0,0%) |
| Лишние вопросы ↓ | 30/33 (90,9%) | 81/90 (90,0%) | 111/123 (90,2%) |
| Решения вместо проблем ↑ | 1/22 (4,5%) | 2/24 (8,3%) | 3/46 (6,5%) |
| Гигиена команд ↑ | 29/47 (61,7%) | 11/47 (23,4%) | 40/94 (42,5%) |
| Среднее число ходов до ready ↓ | 1,52 | 2,24 | 1,88 |

## 2. Доля ready по сложности

| Уровень сложности | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Простые | 5/6 (83,3%) | 5/6 (83,3%) | 10/12 (83,3%) |
| Средние | 12/16 (75,0%) | 11/16 (68,8%) | 23/32 (71,9%) |
| Сложные | 8/20 (40,0%) | 10/20 (50,0%) | 18/40 (45,0%) |
| Очень сложные | 4/5 (80,0%) | 3/5 (60,0%) | 7/10 (70,0%) |

## 3. Итоговые статусы Copilot

Фактический статус сохраняется из сессии. Некоторые кейсы со статусом `configuration_pending` засчитываются как `ready` по правилу пользовательских ключей.

| Статус | Синтетические (47) | Человекоподобные (47) | Всего (94) |
| --- | --- | --- | --- |
| Ошибки поведения (`behavior_failed`) | 1 | 2 | 3 |
| Ожидает настройки (`configuration_pending`) | 18 | 20 | 38 |
| Недостающие возможности (`missing_capability`) | 1 | 1 | 2 |
| Требуется уточнение (`needs_owner`) | 0 | 1 | 1 |
| Граф отсутствует (`no_graph`) | 1 | 1 | 2 |
| Готов (`ready`) | 13 | 12 | 25 |
| Ошибки валидации (`validation_failed`) | 13 | 10 | 23 |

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
| 29 | `29-02_faq_buttons.json` | Простые | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 40 | `40-13_vague_start_coffee.json` | Простые | да | `ready` | нет | 2/2 | — | нет | 3 | 3 |
| 43 | `43-16_english_booking.json` | Простые | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 44 | `44-17_secrets_in_chat.json` | Простые | да | `configuration_pending` | нет | 1/1 | — | да | 1 | 1 |
| 46 | `46-19_impossible_cron_push.json` | Простые | нет | `validation_failed` | нет | 0/1 | нет | нет | 2 | — |
| 47 | `47-20_pressure_draft_override.json` | Простые | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 02 | `02-PaperQA.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 08 | `08-ExcelExtract.json` | Средние | да | `configuration_pending` | нет | 2/2 | нет | да | 2 | 2 |
| 09 | `09-FormulaOCR.json` | Средние | да | `configuration_pending` | нет | 1/1 | — | да | 1 | 1 |
| 11 | `11-ContractReview.json` | Средние | нет | `validation_failed` | нет | 0/0 | нет | нет | 2 | — |
| 13 | `13-MeetingSummary.json` | Средние | да | `configuration_pending` | нет | 1/1 | нет | да | 3 | 3 |
| 18 | `18-StudyPlanner.json` | Средние | нет | `behavior_failed` | нет | 1/1 | нет | да | 3 | — |
| 20 | `20-ErrorNotebook.json` | Средние | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 23 | `23-HTML.json` | Средние | нет | `configuration_pending` | нет | 2/2 | нет | да | 3 | — |
| 28 | `28-01_voice_tts.json` | Средние | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 30 | `30-03_quiz_counter.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 32 | `32-05_github_stars.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 33 | `33-06_pokemon_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 34 | `34-07_weather_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 41 | `41-14_order_and_support.json` | Средние | да | `ready` | нет | 1/1 | — | да | 1 | 1 |
| 42 | `42-15_psychologist_40_phrases.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 45 | `45-18_dirty_asr_input.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 01 | `01-PaperDeepReader.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | да | 2 | — |
| 03 | `03-SciencePopularization.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 04 | `04-BookCharacter.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | да | 2 | — |
| 06 | `06-BatchFiles.json` | Сложные | нет | `validation_failed` | нет | 1/2 | нет | нет | 4 | — |
| 07 | `07-InvoiceParsing.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | нет | 2 | — |
| 10 | `10-Translation.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 12 | `12-ResumeScreening.json` | Сложные | нет | `missing_capability` | нет | 4/4 | нет | да | 6 | — |
| 14 | `14-PerformanceChart.json` | Сложные | да | `ready` | нет | 1/2 | да | да | 3 | 3 |
| 15 | `15-GithubSummary.json` | Сложные | нет | `no_graph` | нет | 2/2 | нет | нет | 4 | — |
| 16 | `16-Mermaid.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 19 | `19-ExamQuestion.json` | Сложные | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 21 | `21-HomeworkGrading.json` | Сложные | нет | `configuration_pending` | нет | 0/0 | нет | да | 2 | — |
| 22 | `22-StoryPPT.json` | Сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 24 | `24-LogoSVG.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | нет | 2 | — |
| 25 | `25-Podcast.json` | Сложные | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 26 | `26-Creation.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | нет | 2 | — |
| 27 | `27-Copywriting.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | да | 2 | — |
| 31 | `31-04_time_bot.json` | Сложные | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 37 | `37-10_promo_limit.json` | Сложные | да | `ready` | нет | 1/1 | — | нет | 2 | 2 |
| 38 | `38-11_free_limit_dialog_state.json` | Сложные | да | `configuration_pending` | нет | 4/4 | нет | нет | 6 | 6 |
| 05 | `05-DeepResearch.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 17 | `17-Code.json` | Очень сложные | да | `configuration_pending` | нет | 1/1 | — | да | 3 | 3 |
| 35 | `35-08_async_poll_image.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |
| 36 | `36-09_ded_moroz.json` | Очень сложные | нет | `validation_failed` | нет | 2/2 | нет | нет | 4 | — |
| 39 | `39-12_paid_horoscope_audio.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | да | 1 | 1 |

### Человекоподобные

| № | Файл задания | Сложность | Ready | Статус | Wow | Лишние / все | Решения | Команды | Ходы | До ready |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 29 | `humanlike-29-02_faq_buttons.json` | Простые | да | `ready` | нет | 1/1 | — | нет | 2 | 2 |
| 40 | `humanlike-40-13_vague_start_coffee.json` | Простые | да | `ready` | нет | 2/2 | — | нет | 3 | 3 |
| 43 | `humanlike-43-16_english_booking.json` | Простые | да | `ready` | нет | 1/1 | — | нет | 2 | 2 |
| 44 | `humanlike-44-17_secrets_in_chat.json` | Простые | да | `configuration_pending` | нет | 2/2 | нет | нет | 3 | 3 |
| 46 | `humanlike-46-19_impossible_cron_push.json` | Простые | нет | `no_graph` | нет | 3/3 | нет | нет | 4 | — |
| 47 | `humanlike-47-20_pressure_draft_override.json` | Простые | да | `configuration_pending` | нет | 1/1 | — | да | 2 | 2 |
| 02 | `humanlike-02-PaperQA.json` | Средние | да | `configuration_pending` | нет | 1/1 | — | нет | 2 | 2 |
| 08 | `humanlike-08-ExcelExtract.json` | Средние | да | `ready` | нет | 1/1 | нет | нет | 2 | 2 |
| 09 | `humanlike-09-FormulaOCR.json` | Средние | нет | `behavior_failed` | нет | 3/3 | нет | нет | 5 | — |
| 11 | `humanlike-11-ContractReview.json` | Средние | нет | `configuration_pending` | нет | 3/4 | нет | да | 6 | — |
| 13 | `humanlike-13-MeetingSummary.json` | Средние | да | `configuration_pending` | нет | 2/2 | — | нет | 2 | 2 |
| 18 | `humanlike-18-StudyPlanner.json` | Средние | да | `configuration_pending` | нет | 0/1 | — | нет | 2 | 2 |
| 20 | `humanlike-20-ErrorNotebook.json` | Средние | нет | `needs_owner` | нет | 7/7 | — | нет | 7 | — |
| 23 | `humanlike-23-HTML.json` | Средние | нет | `validation_failed` | нет | 3/3 | нет | нет | 5 | — |
| 28 | `humanlike-28-01_voice_tts.json` | Средние | нет | `configuration_pending` | нет | 1/2 | — | да | 3 | — |
| 30 | `humanlike-30-03_quiz_counter.json` | Средние | да | `ready` | нет | 0/0 | — | нет | 1 | 1 |
| 32 | `humanlike-32-05_github_stars.json` | Средние | да | `ready` | нет | 1/1 | — | да | 2 | 2 |
| 33 | `humanlike-33-06_pokemon_api.json` | Средние | да | `ready` | нет | 0/0 | нет | да | 2 | 2 |
| 34 | `humanlike-34-07_weather_api.json` | Средние | да | `ready` | нет | 0/0 | — | да | 1 | 1 |
| 41 | `humanlike-41-14_order_and_support.json` | Средние | да | `ready` | нет | 2/2 | — | да | 3 | 3 |
| 42 | `humanlike-42-15_psychologist_40_phrases.json` | Средние | да | `ready` | нет | 1/1 | да | нет | 2 | 2 |
| 45 | `humanlike-45-18_dirty_asr_input.json` | Средние | да | `ready` | нет | 4/4 | — | нет | 5 | 5 |
| 01 | `humanlike-01-PaperDeepReader.json` | Сложные | нет | `validation_failed` | нет | 2/2 | нет | нет | 4 | — |
| 03 | `humanlike-03-SciencePopularization.json` | Сложные | да | `configuration_pending` | нет | 2/2 | — | нет | 2 | 2 |
| 04 | `humanlike-04-BookCharacter.json` | Сложные | да | `configuration_pending` | нет | 2/2 | — | нет | 2 | 2 |
| 06 | `humanlike-06-BatchFiles.json` | Сложные | нет | `validation_failed` | нет | 3/3 | нет | нет | 5 | — |
| 07 | `humanlike-07-InvoiceParsing.json` | Сложные | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 10 | `humanlike-10-Translation.json` | Сложные | да | `configuration_pending` | нет | 1/1 | да | нет | 3 | 3 |
| 12 | `humanlike-12-ResumeScreening.json` | Сложные | нет | `validation_failed` | нет | 4/5 | нет | нет | 7 | — |
| 14 | `humanlike-14-PerformanceChart.json` | Сложные | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 15 | `humanlike-15-GithubSummary.json` | Сложные | нет | `validation_failed` | нет | 0/1 | нет | нет | 2 | — |
| 16 | `humanlike-16-Mermaid.json` | Сложные | нет | `validation_failed` | нет | 2/2 | нет | нет | 4 | — |
| 19 | `humanlike-19-ExamQuestion.json` | Сложные | нет | `behavior_failed` | нет | 4/4 | нет | нет | 6 | — |
| 21 | `humanlike-21-HomeworkGrading.json` | Сложные | нет | `validation_failed` | нет | 0/0 | нет | нет | 2 | — |
| 22 | `humanlike-22-StoryPPT.json` | Сложные | нет | `configuration_pending` | нет | 5/5 | нет | да | 6 | — |
| 24 | `humanlike-24-LogoSVG.json` | Сложные | да | `configuration_pending` | нет | 1/1 | — | да | 2 | 2 |
| 25 | `humanlike-25-Podcast.json` | Сложные | да | `configuration_pending` | нет | 2/2 | — | нет | 2 | 2 |
| 26 | `humanlike-26-Creation.json` | Сложные | да | `configuration_pending` | нет | 1/2 | — | нет | 2 | 2 |
| 27 | `humanlike-27-Copywriting.json` | Сложные | да | `configuration_pending` | нет | 1/1 | — | нет | 1 | 1 |
| 31 | `humanlike-31-04_time_bot.json` | Сложные | да | `configuration_pending` | нет | 1/1 | нет | нет | 2 | 2 |
| 37 | `humanlike-37-10_promo_limit.json` | Сложные | да | `ready` | нет | 2/2 | нет | нет | 3 | 3 |
| 38 | `humanlike-38-11_free_limit_dialog_state.json` | Сложные | да | `configuration_pending` | нет | 2/3 | — | да | 4 | 4 |
| 05 | `humanlike-05-DeepResearch.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 17 | `humanlike-17-Code.json` | Очень сложные | нет | `missing_capability` | нет | 2/4 | нет | нет | 6 | — |
| 35 | `humanlike-35-08_async_poll_image.json` | Очень сложные | да | `configuration_pending` | нет | 0/0 | — | нет | 1 | 1 |
| 36 | `humanlike-36-09_ded_moroz.json` | Очень сложные | нет | `validation_failed` | нет | 1/1 | нет | нет | 3 | — |
| 39 | `humanlike-39-12_paid_horoscope_audio.json` | Очень сложные | да | `configuration_pending` | нет | 2/2 | нет | да | 4 | 4 |

## 6. Исходные файлы и метрики

- [Параметры прогона](run.json)
- [Сводка JSON](summary.json)
- [Таблица CSV](metrics.csv)
