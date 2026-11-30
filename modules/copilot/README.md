# copilot

Копилот: диалог с владельцем и сборка сценариев. Владелец — Леонид. Python.

Сейчас здесь один сервис `s1-scenario-builder`. Роуты и модели генерируются из контракта `api/src/s1-scenario-builder.yaml` в пакет `s1_scenario_builder_api`: сервис наследует `Base…Api` и подключает `router`. У каждого сервиса свой `requirements.txt`.

```bash
python ../../api/build.py --langs python
cd s1-scenario-builder
pip install -r requirements.txt
python main.py
curl localhost:8080/api/scenario-builder/info
```

`build.py` ставит сгенерированный пакет в тот Python, которым его запустили, поэтому запускай его из того же окружения, что и сервис.

Переменные: `PORT` (по умолчанию 8080), `S1_ENV` (по умолчанию `local`).

## Публикация сценария

В `local` и `stage` beta-копилот собирает PRD и карту сценариев в сессии. Создайте сессию через `POST /beta/sessions?userId=UUID`, ведите интервью через `POST /beta/sessions/{id}/messages?userId=UUID`. На стенде эти два пути имеют префикс `/api/scenario-builder`. Укажите одного и того же владельца во всех запросах. Если опустить `userId`, будет использован тестовый владелец. Сессии хранятся в памяти процесса.

Когда в ответе `validation.specification_issues` и `validation.blocking_questions` пусты, владелец может опубликовать одну карточку из `specification.workflows`. Для этого отправьте запрос на внутренний порт копайлота, указав индекс карточки начиная с 0 и номер проверенной редакции из `revision`.

```sh
curl -fsS "$BUILDER_URL/internal/scenario-builder/sessions/$SESSION_ID/workflows/0/publish?userId=$OWNER_ID" \
  -H 'Content-Type: application/json' \
  -d "{\"revision\":$REVISION,\"serviceId\":\"$SERVICE_ID\"}"
```

Копилот запрашивает `GET /v1/workflow/manifest` у валидатора, передаёт модели описания блоков и требования выбранной карточки и сохраняет граф одним `PUT /v1/workflow/{workflowId}/graph`. Если модель сообщает о недостающей возможности или валидатор отклоняет блоки, ручка возвращает 422. Успешный ответ содержит `workflowId` и `entryBlockId` для запуска через `s1-workflow-engine`. При временном сетевом сбое повторите запрос для той же редакции. Новая редакция с тем же внешним входом в той же сессии обновляет прежний граф. При смене команды или публикации из новой сессии задайте прежний `workflowId` в теле запроса для явной замены.

Адрес валидатора задаётся переменной `WORKFLOW_VALIDATOR_URL`. Локальное значение по умолчанию — `http://127.0.0.1:8081`. На стенде для внутренней ручки используйте `kubectl -n system1-stage port-forward svc/s1-scenario-builder 8082:80` и `BUILDER_URL=http://127.0.0.1:8082`.
