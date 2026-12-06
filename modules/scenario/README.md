# Сервисы сценариев

Клиент, в том числе копилот, может получить каталог типов через `GET /api/workflow-validator/workflow/block/manifest` и опубликовать готовый граф через `PUT /api/workflow-validator/workflow/{workflowId}/graph?userId=…`. Тело запроса содержит `serviceId` и массив `blocks`. Поля `blocks[].metadata` в запросе и `blockTypes[].schema` в манифесте содержат JSON в строке. Валидатор разбирает строку параметров, проверяет объект по схеме выбранного типа и одной транзакцией создаёт или заменяет граф в `workflow_validator.workflows` и `workflow_validator.blocks`. Контракты и схемы полей лежат в [api/src](../../api/src).

`s1-workflow-engine` читает определение непосредственно из PostgreSQL. При старте он сохраняет снимок графа и `service_id` в `workflow.runs`. Уже открытый запуск продолжает работать по снимку после редактирования или удаления определения. Чтение запуска и обработка события через API проверяют текущего владельца сервиса в `owners.services`. Временный параметр `userId` нужен до появления аутентификации. Управление графами и запусками доступно внутри кластера.

## Исполнение в диалоге

1. `s1-dialogs` записывает сообщение и публикует его ID в `s1.dialogs.inbound`. Ответ `POST /api/dialogs/message/take` содержит текст и `serviceId` диалога. Исполнитель ищет ожидающие запуски и входы сценариев этого сервиса. При ручном запуске через `POST /api/workflow-engine/run` сервис берётся из сценария. В обоих случаях исполнитель проверяет клиента через `GET /api/dialogs/client` и сверяет ID и статус личного диалога через `POST /api/dialogs/dialog`.
2. Совпадающая команда ожидающего запуска имеет приоритет. Точная внешняя команда (`command.scope=entry`) открывает запуск. Повтор такой команды, пока запуск ждёт ответ, возвращает напоминание. Для текста выбирается ожидание с наибольшим `priority`, при равенстве — открытое последним. Если ожидания нет, обычный текст может открыть граф через `wait_message.scope=entry`. В пределах сервиса допускается по одному внешнему входу для каждой команды и один вход для свободного текста.
3. Исполнитель записывает новое состояние, связь `workflow.inbound_messages.run_id` и исходящие тексты в `workflow.outbound_messages` одной транзакцией. Затем подтверждает вход через `POST /api/dialogs/message/processed`. При повторной доставке уже обработанного ID исполнитель может повторить подтверждение. Если процесс остановился или потерял ответ `take` до сохранения состояния, повторный `take` возвращает 409. Для такого зависшего входа потребуется разбор на стороне диалогов.
4. Исполнитель отправляет текст через `POST /api/dialogs/message` с `direction=outbound`. `s1-dialogs` публикует ответ для `s1-channels-gateway` в `s1.dialogs.outbound`. После временного сбоя исполнитель повторяет отправку. Если ответ HTTP потерян после сохранения сообщения, повтор может создать дубликат. В БД запуска `messages[].dialogsStatus` принимает значения `pending`, `accepted` или `rejected`. `accepted` означает, что `s1-dialogs` вернул HTTP 201 при сохранении текста. Публикация в RabbitMQ проверяется отдельно. Фактическое получение проверяется в канале клиента.

В личном диалоге поддерживается текст. Кнопки сохраняются во внутреннем состоянии запуска. Отправка сообщения без текста завершает диалоговый запуск ошибкой. Для запуска через API используйте `POST /api/workflow-engine/run` с `runId`, `workflowId` и `entryBlockId`, затем `POST /api/workflow-engine/run/{runId}/events` с новым `eventId`. Блоки `create_invoice`, `generate_audio` и `generate_video` пока возвращают ошибку `Provider is not connected`. При заданном `onError` исполнитель переходит к указанному блоку, иначе завершает запуск со статусом `failed`. Входные данные, переменные, результаты блоков и исходящие реплики хранятся в БД исполнителя для каждого запуска. API возвращает `runId`, `workflowId`, `status` и, когда применимо, `blockId` и `error`. Проверить статус можно через `GET /api/workflow-engine/run/{runId}?userId=…`. Пример графа находится в [workflow.example.json](../../docs/workflow/workflow.example.json).

## Выкладка на стенд и в production

ApplicationSet берёт окружения из [iac/envs](../../iac/envs), базы сервисов — из [iac/kubernetes](../../iac/kubernetes). Для stage используются namespace `system1-stage` и тег `master`, для production — `system1` и `prod`. PR запускает проверки, публикация образов для stage выполняется после push в `master`, для production — по тегу `v*`.

До синхронизации подготовьте в источнике External Secrets ключ `<namespace>/s1-workflow-engine` с непустыми `DATABASE_URL` и `RABBITMQ_URL`. Имя Kubernetes Secret совпадает с именем сервиса. В обеих средах исполнитель обращается к `DIALOGS_URL=http://s1-dialogs`. Валидатор берёт `DATABASE_URL` из своего секрета, каталог включён в образ.

- Примените [миграции PostgreSQL](../../db/postgres/migrations) до `V0_0_6__workflow_dialog_messages.sql` включительно. Убедитесь в успешном завершении Flyway Job. DSN исполнителя и валидатора должны указывать на одну базу.
- Валидатору нужны `USAGE` на схемы `owners` и `workflow_validator`, `SELECT` на `owners.services`, `SELECT, INSERT, UPDATE, DELETE` на `workflow_validator.workflows` и `workflow_validator.blocks`.
- Исполнителю нужны `USAGE` на `owners`, `workflow_validator` и `workflow`, `SELECT` на `owners.services` и обе таблицы определений. В `workflow.runs` и `workflow.inbound_messages` нужны `SELECT, INSERT, UPDATE`, в `workflow.outbound_messages` — также `DELETE`.
- При переходе на маршрутизацию по сервисам сначала обновите `s1-dialogs`: движку нужен `serviceId` в ответе `message/take`. Сообщения в очереди по-прежнему содержат ID.
- Для `RABBITMQ_URL` используйте тот же vhost, что у `s1-dialogs`. Исполнитель объявляет durable-очередь `s1.dialogs.inbound` (`configure`), читает её (`read`) и повторно публикует временно не обработанные ID через default exchange (`write` для `amq.default`). При переключении остановите потребителей старого `s1-workflow` до запуска потребителей `s1-workflow-engine`. Реплики разных версий на одной очереди могут разделить входящие сообщения.

После синхронизации проверьте контекст и состояние новой версии. Для `port-forward` нужны права чтения Service, чтения и поиска Pod и `create pods/portforward`.

```bash
kubectl config current-context
kubectl -n system1-stage get deploy s1-workflow-engine s1-workflow-validator s1-dialogs s1-channels-gateway
kubectl -n system1-stage get deploy -l app=s1-workflow
kubectl -n system1-stage rollout status deploy/s1-workflow-engine --timeout=120s
kubectl -n system1-stage auth can-i create pods/portforward
```

Если Pod остался в `CreateContainerConfigError`, выполните `kubectl -n system1-stage describe pod -l app=s1-workflow-engine`. При отсутствующем ключе в секции `Events` указаны его имя и Secret. Исправьте значение в источнике External Secrets и дождитесь синхронизации.

Старый Deployment должен отсутствовать или иметь ноль работающих реплик. Внутренние API для проверки графа и запуска доступны через Service на порту 80, который направляет запросы на порт 8080 контейнера.

## Проверка двух сообщений через curl на stage

Понадобятся Bash под Linux или WSL, curl, jq, UUID владельца тестового сервиса (`OWNER_ID`) и данные активного личного диалога этого сервиса (`DIALOG_ID`, `CLIENT_ID`). Используйте отдельный тестовый чат без открытых сценариев. Для проверки последнего участка доставки этот чат уже должен быть связан работающим `s1-channels-gateway` с вашим тестовым Telegram-ботом. Два запроса создадут сообщения в этом диалоге. Откройте каждый из трёх туннелей в отдельном терминале.

```bash
kubectl -n system1-stage port-forward svc/s1-workflow-validator 8081:80
kubectl -n system1-stage port-forward svc/s1-workflow-engine 8080:80
kubectl -n system1-stage port-forward svc/s1-dialogs 8082:80
```

В четвёртом терминале задайте UUID владельца, диалога и участника. Следующие блоки выполняются в одной Bash-сессии. При публикации валидатор проверит владельца сервиса. Граф получает новый UUID и уникальную команду `/smoke_…`.

```bash
set -euo pipefail
SERVICE_ID=00000000-0000-0000-0000-000000000101
: "${OWNER_ID:?Задайте UUID владельца тестового сервиса}"
: "${DIALOG_ID:?Задайте UUID тестового диалога}" "${CLIENT_ID:?Задайте UUID участника}"
V=http://127.0.0.1:8081
E=http://127.0.0.1:8080
D=http://127.0.0.1:8082
WF=$(cat /proc/sys/kernel/random/uuid)
TAG=${WF%%-*}
COMMAND=/smoke_$TAG
PROMPT="Smoke $TAG — введите имя"
DONE="Smoke $TAG — готово"

curl -fsS "$E/readyz" | jq -e '.status == "ok"'

curl -fsS "$V/api/workflow-validator/workflow/block/manifest?userId=$OWNER_ID" |
  jq -e '.blockTypes | any(.type=="command" and (.schema | fromjson | type)=="object")'

jq -n --arg s "$SERVICE_ID" --arg cmd "$COMMAND" --arg ask "$PROMPT" --arg done "$DONE" \
  '{serviceId:$s, blocks:[
    {id:"start",type:"command",metadata:{command:$cmd,scope:"entry",next:"ask"}},
    {id:"ask",type:"send_message",metadata:{text:$ask,next:"name"}},
    {id:"name",type:"wait_message",metadata:{saveAs:"name",next:"done"}},
    {id:"done",type:"send_message",metadata:{text:$done}}]} | .blocks |= map(.metadata |= tojson)' |
  curl -fsS -X PUT "$V/api/workflow-validator/workflow/$WF/graph?userId=$OWNER_ID" \
    -H 'Content-Type: application/json' --data-binary @- |
  jq -e --arg wf "$WF" --arg s "$SERVICE_ID" '.workflowId==$wf and .serviceId==$s'
```

Отправьте команду через `s1-dialogs`. Связь между ID сообщения и запуском появляется после сохранения в БД. Функция ждёт до 45 секунд, пока исполнитель обработает сообщение.

```bash
incoming() {
  jq -n --arg d "$DIALOG_ID" --arg c "$CLIENT_ID" --arg text "$1" --arg id "$2" \
    '{dialogId:$d,clientId:$c,direction:"inbound",text:$text,externalId:$id}' |
    curl -fsS --max-time 10 "$D/api/dialogs/message" -H 'Content-Type: application/json' --data-binary @- |
    jq -er '.id'
}

response=$(mktemp)
trap 'rm -f -- "$response"' EXIT
lookup() {
  local id=$1 deadline=$((SECONDS + 45)) code
  while (( SECONDS < deadline )); do
    code=$(curl -sS --max-time 5 -o "$response" -w '%{http_code}' \
      "$E/api/workflow-engine/run/by-message/$id?userId=$OWNER_ID") || return 1
    case "$code" in
      200) cat "$response"; return ;;
      404) sleep 1 ;;
      *) cat "$response" >&2; return 1 ;;
    esac
  done
  echo "Нет запуска для входящего сообщения $id" >&2
  return 1
}

FIRST=$(incoming "$COMMAND" "$WF-start")
STARTED=$(lookup "$FIRST")
RUN=$(jq -er --arg wf "$WF" 'select(.workflowId==$wf and .status=="waiting_message" and .blockId=="name") | .runId' <<<"$STARTED")
printf 'workflow=%s firstMessage=%s run=%s\n' "$WF" "$FIRST" "$RUN"
```

В тестовом Telegram появится «Smoke … — введите имя». Отправьте вторую реплику через тот же диалог и проверьте, что завершился тот же запуск.

```bash
SECOND=$(incoming 'Саша' "$WF-name")
FINISHED=$(lookup "$SECOND")
jq -e --arg run "$RUN" --arg wf "$WF" \
  '.workflowId==$wf and .runId==$run and .status=="completed"' <<<"$FINISHED"

```

Ожидаемый результат — один `runId` для обоих ID и `status=completed`. Последний шаг — убедиться, что в том же тестовом Telegram появились обе фразы с текущим `TAG` в правильном порядке. Проверка использует только свой диалог, регистрацию тестовой команды можно снять после прогона. История запуска сохранится.

```bash
curl -fsS -X DELETE "$V/api/workflow-validator/workflow?workflowId=$WF&userId=$OWNER_ID"
```

## Выражения и составные блоки

В `set.assign[].value`, `expect`, `when`, `match`, `update` и `condition.cases[].expr` строка содержит CEL без префикса. Например, `size(state.cart)` возвращает число, а `"ready"` — строку. В `send_message.text` выражения записываются внутри `{{ … }}`. Путь назначения в `var` задаётся буквально. Старые `{ref}`, `set_value` и `add_value` поддерживаются.

`set` выполняет операции по порядку. При ошибке пакет откатывается и выбирается переход `invalid`. Ложное предусловие выбирает `conflict`. Успешный результат содержит `changed` и `before` с исходными значениями по полным путям. В операциях над списком `it` содержит текущий элемент, а `value` — значение операции.

При первой публикации экземпляр компонента содержит `definition`. Имя и версия определяют неизменяемую запись в каталоге сервиса. Следующий граф может передать имя в `type` и только `version`, `settings`, `args` и `on` в метаданных. Каталог доступен через `GET /api/workflow-validator/workflow/block/manifest?serviceId=…&userId=…`. Публичная настройка указывает на внутренний блок и поле его метаданных через JSON Pointer. Внутри доступны `args`, `config`, `local` и результаты соседних шагов в `steps`. Переход `@имя` завершает компонент через объявленный порт.

[Пример обращения в поддержку](../../docs/workflow/support.component.json) включает два вложенных компонента, сохранение ответа и заглушку `handoff_support`. Заглушка возвращает ошибку с кодом `handoff_unavailable`. Клиент получает текст из ветки `onError`.

## Локальный стенд пресетов

Стенд использует обычные HTTP-обработчики валидатора и движка, отдельный PostgreSQL и каталог примеров. Раздел «Каталог пресетов» открывает сценарий, в котором используется выбранный блок. В карточке можно изменить настройки, раскрыть внутренние шаги и пройти ожидание. Свёрнутая карточка показывает ожидание всего пресета. При раскрытии отмечен внутренний блок, на котором остановился движок. После перезагрузки вкладки UI запрашивает сохранённый запуск по его ID.

Определение находится в `workflow_validator.preset_versions`. Сценарий хранит `type: "preset"` и `metadata` с `presetType`, `version`, `settings`, `args` и `on`. Публикация раскрывает ссылку для исполняемого графа. Запущенный экземпляр продолжает работать по своему снимку. Манифест отдаёт публичные интерфейсы в поле `x-s1-presets` схемы блока `preset`. Для локального копилота задайте `WORKFLOW_PRESET_MANIFEST_URL=http://127.0.0.1:18163/api/workflow-validator/workflow/block/manifest`.

В корне репозитория соберите API через `python3 api/build.py --langs go ts`. Для первого запуска создайте отдельную пустую БД на локальном PostgreSQL и примените миграции:

```bash
createdb system1_preset_preview
export DATABASE_URL=postgresql:///system1_preset_preview
for migration in db/postgres/migrations/*.sql; do
  psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f "$migration" || exit 1
done
```

В первом терминале с этим же `DATABASE_URL`:

```bash
cd modules/scenario
go run -tags presetpreview ./cmd/preset-preview
```

Во втором терминале из корня репозитория:

```bash
cd modules/ui
npm ci
VITE_PRESET_PREVIEW=1 npm run dev -- --host 127.0.0.1 --port 5178 --strictPort
```

Откройте [локальный стенд](http://localhost:5178/preset-preview). Платёж и генерация медиа возвращают тестовые результаты. Расписание и прайс взяты из примера, часы и ответ мастера управляются вручную. Определения для демонстрации устанавливаются только в БД стенда.

Примеры каталога включают заказ тиража, анкету партнёра, сверку поставки, подборку закупок, групповой сбор, разбор пробника и маршрутизацию обращений. Для проверки этих маршрутов на запущенном стенде выполните из корня репозитория `python3 modules/scenario/cmd/preset-preview/verify_examples.py`.
