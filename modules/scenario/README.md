# Сервисы сценариев

Клиент, в том числе копилот, может получить каталог типов через `GET /v1/workflow/block/manifest` и опубликовать готовый граф через `PUT /v1/workflow/{workflowId}/graph?userId=…`. Тело запроса содержит `serviceId` и массив `blocks`. Поля `blocks[].metadata` в запросе и `blockTypes[].schema` в манифесте содержат JSON в строке. Валидатор разбирает строку параметров, проверяет объект по схеме выбранного типа и одной транзакцией создаёт или заменяет граф в `workflow_validator.workflows` и `workflow_validator.blocks`. Контракты и схемы полей лежат в [api/src](../../api/src).

`s1-workflow-engine` читает определение непосредственно из PostgreSQL. При старте он сохраняет снимок графа и `service_id` в `workflow.runs`. Уже открытый запуск продолжает работать по снимку после редактирования или удаления определения. Чтение запуска и обработка ручного события проверяют текущего владельца сервиса в `owners.services`. Временный параметр `userId` нужен до появления аутентификации. Управление графами и запусками доступно внутри кластера.

## Исполнение в диалоге

1. `s1-dialogs` записывает входящее сообщение и публикует его ID в `s1.dialogs.inbound`. Исполнитель забирает текст через `POST /api/dialogs/message/take`. Исполнитель временно обрабатывает диалоги одного тестового сервиса `00000000-0000-0000-0000-000000000101`. Через `GET /api/dialogs/client` он проверяет, что клиент принадлежит этому сервису, затем через `POST /api/dialogs/dialog` сверяет ID и статус личного диалога. Этот метод dialogs может создать личный диалог, если у клиента сервиса его ещё нет. Сценарий запускается только при совпадении с переданным диалогом. Та же проверка действует при ручном запуске с `dialogId` и `clientId`.
2. Совпадающая команда ожидающего запуска имеет приоритет. Точная внешняя команда (`command.scope=entry`) открывает запуск. Повтор такой команды, пока запуск ждёт ответ, возвращает напоминание. Для текста выбирается ожидание с наибольшим `priority`, при равенстве — открытое последним. Если ожидания нет, обычный текст может открыть граф через `wait_message.scope=entry`. В пределах сервиса допускается по одному внешнему входу для каждой команды и один вход для свободного текста.
3. Исполнитель записывает новое состояние, связь `workflow.inbound_messages.run_id` и исходящие тексты в `workflow.outbound_messages` одной транзакцией. Затем подтверждает вход через `POST /api/dialogs/message/processed`. При повторной доставке уже обработанного ID исполнитель может повторить подтверждение. Если процесс остановился или потерял ответ `take` до сохранения состояния, повторный `take` возвращает 409. Для такого зависшего входа потребуется разбор на стороне диалогов.
4. Исполнитель отправляет текст через `POST /api/dialogs/message` с `direction=outbound`. `s1-dialogs` публикует ответ для `s1-channels-gateway` в `s1.dialogs.outbound`. После временного сбоя исполнитель повторяет отправку. Если ответ HTTP потерян после сохранения сообщения, повтор может создать дубликат. Поле `messages[].dialogsStatus` показывает `pending`, `accepted` или `rejected`. `accepted` означает, что `s1-dialogs` вернул HTTP 201 при сохранении текста. Публикация в RabbitMQ проверяется отдельно. Фактическое получение проверяется в канале клиента.

В личном диалоге поддерживается текст. Кнопки сохраняются в представлении запуска. Отправка сообщения без текста завершает диалоговый запуск ошибкой. Для создания счёта и генерации аудио или видео исполнитель переходит по `onError`, если в графе задан такой переход. Иначе запуск завершается ошибкой. Для ручного прогона есть `POST /v1/workflow/run` с `runId`, `workflowId` и `entryBlockId`, затем `POST /v1/workflow/run/{runId}/events` с новым `eventId`. Без привязки к диалогу результаты сообщений доступны в `messages`, оплата и генерация симулируются. Поля запуска `input`, `state` и `results` содержат JSON-объекты в строках. Опциональные `messages[].media` и `messages[].buttons` содержат соответственно объект и массив в строке. Состояние возвращает `GET /v1/workflow/run/{runId}?userId=…`. Пример графа для ручного прогона находится в [workflow.example.json](../../docs/workflow/workflow.example.json).

## Локальная сквозная проверка

Для запуска нужны Bash, Docker, Go 1.25, JDK 21, Node.js с Redocly CLI, Git и curl. Активируйте Python venv и запустите проверку из корня репозитория.

```bash
python -m pip install pyyaml httpx
bash modules/scenario/integration/run.sh
```

Скрипт генерирует API и sqlc, создаёт PostgreSQL и RabbitMQ в отдельных контейнерах, применяет SQL-миграции, загружает тестового владельца и запускает Go- и Python-проверки. Сквозной тест обращается по HTTP к валидатору, исполнителю и штатному сервису диалогов. Он публикует граф, запускает его командой, меняет определение во время ожидания и проверяет продолжение по снимку и обе исходящие реплики в изолированном брокере. Подготовленные API и sqlc можно переиспользовать с `--skip-generation`. `bash modules/scenario/integration/run.sh --help` перечисляет параметры подключения к своей изолированной среде. На общей очереди стенда используйте проверку ниже.

## Выкладка на стенд и в production

ApplicationSet берёт окружения из [iac/envs](../../iac/envs), базы сервисов — из [iac/kubernetes](../../iac/kubernetes). Для stage используются namespace `system1-stage` и тег `master`, для production — `system1` и `prod`. PR запускает проверки, публикация образов для stage выполняется после push в `master`, для production — по тегу `v*`.

До синхронизации подготовьте в источнике External Secrets ключ `<namespace>/s1-workflow-engine` с непустыми `DATABASE_URL` и `RABBITMQ_URL`. Имя Kubernetes Secret совпадает с именем сервиса. В обеих средах исполнитель обращается к `DIALOGS_URL=http://s1-dialogs`. Валидатор берёт `DATABASE_URL` из своего секрета, каталог включён в образ.

- Примените [миграции PostgreSQL](../../db/postgres/migrations) до `V0_0_6__workflow_dialog_messages.sql` включительно. Убедитесь в успешном завершении Flyway Job. DSN исполнителя и валидатора должны указывать на одну базу.
- Валидатору нужны `USAGE` на схемы `owners` и `workflow_validator`, `SELECT` на `owners.services`, `SELECT, INSERT, UPDATE, DELETE` на `workflow_validator.workflows` и `workflow_validator.blocks`.
- Исполнителю нужны `USAGE` на `owners`, `workflow_validator` и `workflow`, `SELECT` на `owners.services` и обе таблицы определений. В `workflow.runs` и `workflow.inbound_messages` нужны `SELECT, INSERT, UPDATE`, в `workflow.outbound_messages` — также `DELETE`.
- Для `RABBITMQ_URL` используйте тот же vhost, что у `s1-dialogs`. Исполнитель объявляет durable-очередь `s1.dialogs.inbound` (`configure`), читает её (`read`) и повторно публикует временно не обработанные ID через default exchange (`write` для `amq.default`). При переключении остановите потребителей старого `s1-workflow` до запуска потребителей `s1-workflow-engine`. Реплики разных версий на одной очереди могут разделить входящие сообщения.

После синхронизации проверьте контекст и состояние новой версии. Для `port-forward` нужны права чтения Service, чтения и поиска Pod и `create pods/portforward`.

```bash
kubectl config current-context
kubectl -n system1-stage get deploy s1-workflow-engine s1-workflow-validator s1-dialogs s1-channels-gateway
kubectl -n system1-stage get deploy -l app=s1-workflow
kubectl -n system1-stage rollout status deploy/s1-workflow-engine --timeout=120s
kubectl -n system1-stage auth can-i create pods/portforward
curl -fsS https://stage.system1.pro/v1/workflow/run/info | jq -e '.service == "s1-workflow-engine" and .env == "stage"'
```

Если Pod остался в `CreateContainerConfigError`, выполните `kubectl -n system1-stage describe pod -l app=s1-workflow-engine`. При отсутствующем ключе в секции `Events` указаны его имя и Secret. Исправьте значение в источнике External Secrets и дождитесь синхронизации.

Старый Deployment должен отсутствовать или иметь ноль работающих реплик. Внешний `/v1/workflow/run/info` подтверждает имя и окружение. Внутренние API для проверки графа и запуска доступны через Service на порту 80, который направляет запросы на порт 8080 контейнера.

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

curl -fsS "$V/v1/workflow/block/manifest?userId=$OWNER_ID" |
  jq -e '.blockTypes | any(.type=="command" and (.schema | fromjson | type)=="object")'

jq -n --arg s "$SERVICE_ID" --arg cmd "$COMMAND" --arg ask "$PROMPT" --arg done "$DONE" \
  '{serviceId:$s, blocks:[
    {id:"start",type:"command",metadata:{command:$cmd,scope:"entry",next:"ask"}},
    {id:"ask",type:"send_message",metadata:{text:$ask,next:"name"}},
    {id:"name",type:"wait_message",metadata:{saveAs:"name",next:"done"}},
    {id:"done",type:"send_message",metadata:{text:$done}}]} | .blocks |= map(.metadata |= tojson)' |
  curl -fsS -X PUT "$V/v1/workflow/$WF/graph?userId=$OWNER_ID" \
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
      "$E/v1/workflow/run/by-message/$id?userId=$OWNER_ID") || return 1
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

В тестовом Telegram появится «Smoke … — введите имя». Отправьте вторую реплику через тот же диалог и проверьте найденный запуск, сохранённое имя и приём обоих исходящих сообщений сервисом диалогов.

```bash
SECOND=$(incoming 'Саша' "$WF-name")
FINISHED=$(lookup "$SECOND")
jq -e --arg run "$RUN" --arg wf "$WF" \
  '.workflowId==$wf and .runId==$run and .status=="completed" and (.input | fromjson | .name)=="Саша"' <<<"$FINISHED"

deadline=$((SECONDS + 45))
while :; do
  curl -fsS --max-time 5 "$E/v1/workflow/run/$RUN?userId=$OWNER_ID" -o "$response"
  if jq -e --arg ask "$PROMPT" --arg done "$DONE" \
    '([.messages[].text]==[$ask,$done]) and all(.messages[]; .dialogsStatus=="accepted")' "$response" >/dev/null; then
    break
  fi
  if (( SECONDS >= deadline )) || jq -e 'any(.messages[]; .dialogsStatus=="rejected")' "$response" >/dev/null; then
    cat "$response" >&2
    exit 1
  fi
  sleep 1
done
jq '{runId,status,input,messages:[.messages[] | {text,dialogsStatus}]}' "$response"
```

Ожидаемый результат — один `runId` для обоих ID, `status=completed`, `input.name="Саша"` и два `dialogsStatus=accepted`. Последний шаг — убедиться, что в том же тестовом Telegram появились обе фразы с текущим `TAG` в правильном порядке. Проверка использует только свой диалог, регистрацию тестовой команды можно снять после прогона. История запуска сохранится.

```bash
curl -fsS -X DELETE "$V/v1/workflow?workflowId=$WF&userId=$OWNER_ID"
```
