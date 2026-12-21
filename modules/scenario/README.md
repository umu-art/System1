# Сервисы сценариев

Клиент, в том числе копилот, может получить каталог типов через `GET /api/workflow-validator/workflow/block/manifest` и опубликовать готовый граф через `PUT /api/workflow-validator/workflow/{workflowId}/graph?userId=…`. Тело запроса содержит `serviceId` и массив `blocks`. Поля `blocks[].metadata` в запросе и `blockTypes[].schema` в манифесте содержат JSON в строке. Валидатор разбирает строку параметров, проверяет объект по схеме выбранного типа и одной транзакцией создаёт или заменяет граф в `workflow_validator.workflows` и `workflow_validator.blocks`. Контракты и схемы полей лежат в [api/src](../../api/src).

`s1-workflow-engine` читает определение непосредственно из PostgreSQL. При старте он сохраняет снимок графа и `service_id` в `workflow.runs`. Уже открытый запуск продолжает работать по снимку после редактирования или удаления определения. Чтение запуска и обработка события через API проверяют текущего владельца сервиса в `owners.services`. Временный параметр `userId` нужен до появления аутентификации. Управление графами и запусками доступно внутри кластера.

## Исполнение в диалоге

1. `s1-dialogs` записывает сообщение и публикует его ID в `s1.dialogs.inbound`. Ответ `POST /api/dialogs/message/take` содержит `serviceId` диалога, текст и/или `fileIds`. Исполнитель ищет ожидающие запуски и входы сценариев этого сервиса. При ручном запуске через `POST /api/workflow-engine/run` сервис берётся из сценария. В обоих случаях исполнитель проверяет клиента через `GET /api/dialogs/client` и сверяет ID и статус личного диалога через `POST /api/dialogs/dialog`.
2. Совпадающая команда ожидающего запуска имеет приоритет. Точная внешняя команда (`command.scope=entry`) открывает запуск. Повтор такой команды, пока запуск ждёт ответ, возвращает напоминание. Для обычного сообщения выбирается ожидание с наибольшим `priority`, при равенстве — открытое последним. Если ожидания нет, сообщение, в том числе без подписи, может открыть граф через `wait_message.scope=entry`. В пределах сервиса допускается по одному внешнему входу для каждой команды и один вход для остальных сообщений.
3. Исполнитель записывает новое состояние, связь `workflow.inbound_messages.run_id` и очередь ответов `workflow.outbound_messages` одной транзакцией. Затем подтверждает вход через `POST /api/dialogs/message/processed`. При повторной доставке уже обработанного ID исполнитель может повторить подтверждение. Если процесс остановился или потерял ответ `take` до сохранения состояния, повторный `take` возвращает 409. Для такого зависшего входа потребуется разбор на стороне диалогов.
4. Исполнитель отправляет текст и/или идентификаторы файлов через `POST /api/dialogs/message` с `direction=outbound`. `s1-dialogs` публикует ответ для `s1-channels-gateway` в `s1.dialogs.outbound`. После временного сбоя исполнитель повторяет отправку. Если ответ HTTP потерян после сохранения сообщения, повтор может создать дубликат. В БД запуска `messages[].dialogsStatus` принимает значения `pending`, `accepted` или `rejected`. `accepted` означает, что `s1-dialogs` вернул HTTP 201 при сохранении сообщения. Публикация в RabbitMQ проверяется отдельно. Фактическое получение проверяется в канале клиента.

В личном диалоге доступны [файлы и текст](#файлы-в-диалоге). Кнопки сохраняются во внутреннем состоянии запуска. Для запуска через API используйте `POST /api/workflow-engine/run` с `runId`, `workflowId` и `entryBlockId`, затем `POST /api/workflow-engine/run/{runId}/events` с новым `eventId`. При заданном `onError` исполнитель переходит к указанному блоку, иначе завершает запуск со статусом `failed`. Входные данные, переменные, результаты блоков и исходящие реплики хранятся в БД исполнителя для каждого запуска. API возвращает `runId`, `workflowId`, `status` и, когда применимо, `blockId` и `error`. Проверить статус можно через `GET /api/workflow-engine/run/{runId}?userId=…`. Пример графа находится в [workflow.example.json](../../docs/workflow/workflow.example.json).

## Выкладка на стенд и в production

ApplicationSet берёт окружения из [iac/envs](../../iac/envs), базы сервисов — из [iac/kubernetes](../../iac/kubernetes). Для stage используются namespace `system1-stage` и тег `master`, для production — `system1` и `prod`. PR запускает проверки, публикация образов для stage выполняется после push в `master`, для production — по тегу `v*`.

До синхронизации подготовьте в источнике External Secrets ключ `<namespace>/s1-workflow-engine` с непустыми `DATABASE_URL` и `RABBITMQ_URL`. Имя Kubernetes Secret совпадает с именем сервиса. В обеих средах исполнитель обращается к `DIALOGS_URL=http://s1-dialogs`. Валидатор берёт `DATABASE_URL` из своего секрета, каталог включён в образ.

- Примените [миграции PostgreSQL](../../db/postgres/migrations) как минимум до `V0_0_14__workflow_http_request.sql` включительно. Убедитесь в успешном завершении Flyway Job. DSN исполнителя и валидатора должны указывать на одну базу.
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

## Файлы в диалоге

[Файловый сервис](../../api/src/s1-files.yaml) уже умеет импортировать файлы по ссылке, сохранять переданные байты, выдавать списки, метаданные и содержимое. Для разовой отправки подходит файл диалога. Для многократной отправки, например прайс-листа, заранее загрузите общий файл через `uploadServiceFile` или `importServiceFile` и возьмите его ID из ответа или `listServiceFiles`. В `s1-dialogs` движок передаёт `fileIds` и при необходимости текст. Содержимое файла в сообщение не вкладывается.

### Скачать и отправить

В блоке `http` с ID `download` задайте следующие метаданные. Замените пример адреса на публичный HTTPS-адрес файла. Если генератор выдаёт ID задания, его можно подставить в сегмент пути через `path_params` после успешного `poll_http`.

```json
{
  "method": "GET",
  "url": "https://example.org/video.mp4",
  "response": {"type": "file", "kind": "video", "name": "video.mp4"},
  "on": {"success": "reply", "error": "failed", "timeout": "failed"}
}
```

Метаданные блока `reply` типа `send_message` выглядят так. Для отправки без подписи уберите `text`. Для `failed` подойдёт `send_message` с текстом «Не удалось скачать видео».

```json
{"text": "Ваше видео", "fileIds": [{"ref": "download.result.body.id"}]}
```

Примеры показывают содержимое `metadata`. При публикации графа сериализуйте каждый объект в JSON-строку. Для одного файла без подписи работает и `{"media":{"ref":"download.result.body"}}`. Для готового общего файла сервиса укажите его UUID строкой в массиве `fileIds`. Можно смешивать UUID и ссылки. Порядок сохраняется.

### Скачать вложения из JSON-ответа

Если генератор вернул текст в `text`, массив ссылок на картинки в `images` и ссылку на документ в `report`, настройте блок `http` с ID `generate` так.

```json
{
  "method": "POST",
  "url": "https://example.org/generate",
  "response": {
    "type": "json",
    "files": [
      {"source": "response.body.images", "kind": "photo"},
      {"source": "response.body.report", "name": "report.pdf"}
    ]
  },
  "on": {"success": "reply", "error": "failed", "timeout": "failed"}
}
```

В `reply` типа `send_message` передайте текст и все сохранённые вложения.

```json
{
  "text": {"ref": "generate.result.body.text"},
  "fileIds": {"ref": "generate.result.fileIds"}
}
```

Для асинхронной генерации перенесите тот же объект `response` в `request.response` блока `poll_http`. В ссылках из `reply` укажите ID этого блока. Движок начинает скачивание после выполнения `success_when`. Условие `failure_when` по-прежнему проверяется первым.

- В `source` укажите CEL-выражение, которое возвращает строку или список строк. Для массива объектов подойдёт `response.body.files.map(f, f.url)`. Для необязательного поля используйте `has(response.body.images) ? response.body.images : []`. Пустой список даёт `fileIds: []`. Укажите текст, если отправляете такой ответ.
- Движок проверяет публичный HTTPS-адрес каждой ссылки и передаёт её в `POST /api/files/file/import` вместе с `serviceId`, `dialogId`, `kind` и необязательным `name`. Файл скачивает и сохраняет `s1-files`. Заголовки исходного запроса провайдеру в импорт не копируются. Нужна ссылка, которая работает без этих заголовков. Подписанные URL из ответа сохраняются в состоянии запуска, учитывайте срок их действия и права на просмотр.
- До 10 файлов на ответ, до трёх импортов одновременно на задание. Порядок задают правила и позиции в массивах. У `/import` нет параметра предельного размера. Workflow проверяет лимит 20 МиБ на файл по метаданным после сохранения. Слишком большой файл может остаться в хранилище. Повторное разрешение адреса и обработка редиректов при скачивании зависят от `s1-files`.
- На каждый вызов импорта действует `timeout_ms` блока. Для `http` действует остаток общего бюджета участка в 20 секунд, после успешного `poll_http` начинается новый участок.
- Очередь PostgreSQL сохраняет результат провайдера перед скачиванием. До завершения всех загрузок запуск остаётся в `waiting_http`. При ошибке одного файла движок отменяет остальные загрузки, переходит по `on.error` или `on.timeout` и не выдаёт частичный список. Уже загруженные файлы остаются в диалоге. Прерванное скачивание не запускает генерацию повторно. Поля `status`, `attempts` и `body` относятся к исходному запросу.

### Получить файлы от клиента

Блок `wait_message` с ID `ask` принимает в том числе сообщение без текста. Текст остаётся в `ask.result.text` и в переменной `saveAs`, если она указана. Для пересылки вложений из того же диалога используйте `{"fileIds":{"ref":"ask.result.fileIds"}}`. Для первого файла доступен путь `ask.result.fileIds.0`. Перед отправкой без подписи проверьте `size(steps.ask.result.fileIds) > 0` в `condition`. Пустой список по ссылке допустим при наличии текста.

В `steps.ask.result.files` доступны метаданные в том же порядке, что и в `fileIds`. Например, условие `size(steps.ask.result.files) > 0 && steps.ask.result.files[0].kind == "photo"` проверит, что первым вложением пришло фото. В объекте есть `id`, `kind`, `mimeType`, `name` и `size` в байтах. Удалённые и чужие файлы пропускаются. Для текстового сообщения оба массива пусты. Если нет ни текста, ни доступных вложений, блок продолжает ждать.

### Передать файлы из диалога в API нейросети

Блок `http` может читать вложения из `s1-files` и передавать их провайдеру. В примере `ask` — ID блока `wait_message`. Проверьте наличие файлов условием `size(steps.ask.result.fileIds) > 0`. Адрес, имя поля и параметры формы замените на предусмотренные вашим API. Секрет `ai_key` нужно задать для адреса провайдера в настройках HTTP.

```json
{
  "method": "POST",
  "url": "https://ai.example.org/edit",
  "headers": {"Authorization": {"$secret": "ai_key", "prefix": "Bearer "}},
  "body": {
    "type": "multipart",
    "value": {
      "fields": {"prompt": {"$cel": "steps.ask.result.text"}},
      "files": {"image": {"$cel": "steps.ask.result.fileIds[0]"}}
    }
  },
  "response": {
    "type": "json",
    "files": [{"source": "response.body.images", "kind": "photo"}]
  },
  "on": {"success": "reply", "error": "failed", "timeout": "failed"}
}
```

Если блок называется `edit`, в `reply` используйте `{"fileIds":{"ref":"edit.result.fileIds"}}`. Для передачи всех входящих файлов в одном поле формы укажите `"image": {"$cel": "steps.ask.result.fileIds"}`. Движок повторит поле для каждого файла по порядку. Можно задать и несколько имён полей. Допустимы UUID файлов текущего диалога и общих файлов сервиса.

Если API ожидает только байты, замените `body` на следующий объект.

```json
{"type": "file", "value": {"$cel": "steps.ask.result.fileIds[0]"}}
```

- Оба режима работают в диалоге для POST, PUT и PATCH. Движок сам задаёт `Content-Type` по MIME-типу файла либо формирует `multipart/form-data` с разделителем. Указывать этот заголовок вручную нельзя.
- До 10 непустых файлов общим размером до 20 МиБ, до 1 МиБ текстовых полей формы. Типы значений полей — строки, числа и логические значения. Проверка доступа ко всем файлам предшествует передаче данных. Потоки открываются заново при каждой разрешённой попытке. Чтение содержимого и отправка входят в таймаут попытки.
- Внешний провайдер получает содержимое выбранных файлов. Сценарий должен явно выбрать вложения. В состояние запуска бинарное тело запроса не записывается.

### Настройка и ограничения

- Для скачивания и отправки файлов во внешний API задайте `FILES_URL` в секрете движка, например `http://s1-files`. Движку нужен доступ к файловому сервису и для любых вложений нужны права `USAGE` на схему `files` и `SELECT` на `files.files`. Для пересылки существующих файлов достаточно доступа к таблице и штатной интеграции с диалогами. Новых миграций нет.
- Для прямого бинарного ответа `response.type=file` воркер читает ответ вне транзакции и передаёт поток в [s1-files](../../api/src/s1-files.yaml) через `uploadFile`. Заголовки провайдера и URL в файловый сервис не передаются. Выберите `photo`, `video`, `audio` или `document` (по умолчанию). MIME-тип берётся из ответа, запасное значение — `application/octet-stream`. В состоянии остаются `id`, `kind`, `name`, `mimeType` и размер `size` в байтах.
- Файл должен быть непустым и не больше 20 МиБ. Скачивание и загрузка делят таймаут попытки до 10 секунд. При ошибке загрузки срабатывает `on.error`, при истечении времени — `on.timeout`. Поле `result.status` относится к провайдеру. После начала загрузки движок не повторяет создание файла. Если сохранение прошло, но ответ потерялся, файл может остаться без сообщения.
- Перед отправкой движок берёт ID из сохранённого сообщения и проверяет каждый файл. Допустимы неудалённые файлы текущего диалога и общие файлы своего сервиса. Если хотя бы один недоступен, вся реплика получает `dialogsStatus=rejected`. Это асинхронный результат отправки, граф уже может завершиться. [Диалоги](../../api/src/s1-dialogs.yaml) получают ID, шлюз каналов сам читает содержимое. Статус `accepted` подтверждает только сохранение в диалогах.
- Скачивание требует запуска с диалогом. Ручной ввод событий через API остаётся текстовым. Для бинарного ответа по известному адресу после `poll_http` используйте отдельный `http` с `response.type=file`. Для ссылок из JSON используйте `request.response.files` в самом `poll_http`. Встраивание файлов в JSON через Base64 и разбор ответов `multipart/mixed` пока не поддерживаются.

## HTTP-запрос из сценария

Блок `http` выполняет запрос к публичному HTTPS API. В `metadata` задаются метод, полный `url`, параметры `query`, заголовки `headers`, тело `body` и формат `response.type` (`json`, `text` или `file`). В параметрах, заголовках и теле объект `{"$cel":"input.city"}` подставляет значение из контекста. Ответ 2xx доступен в `steps.<id>.result.status` и `steps.<id>.result.body`. Граф задаёт переходы в `on.success`, `on.error` и `on.timeout`. Таймаут по умолчанию и верхний предел для запроса — 10 секунд. Тело JSON и текстовый ответ ограничены 1 МиБ. Движок соединяется с публичным IP по проверенному HTTPS и обрабатывает 3xx как ошибку.

Для проверки передачи тестового токена можно указать `"headers": {"Authorization":"Bearer demo-token"}` в метаданных запроса к своему тестовому API. Метаданные сохраняются в графе, поэтому реальные ключи требуют отдельного хранения. Перед сетевым вызовом движок сохраняет прогресс и ставит HTTP-шаг в очередь PostgreSQL. Пока шаг ожидает выполнения или ответа, запуск имеет статус `waiting_http`. Воркеры выполняют запросы разных запусков параллельно. Число воркеров на реплику задаётся переменной `WORKFLOW_HTTP_REQUEST_WORKERS` из секрета движка и по умолчанию равно 4. В рамках запуска очередь соблюдает порядок шагов графа. Завершённые HTTP-шаги остаются в `workflow.http_requests` с отметками времени, HTTP-статусом и исходом. Если аренда воркера истекла и исход запроса неизвестен, блок переходит в `on.error`. Для операций с внешними побочными эффектами используйте идемпотентность API провайдера.


### Поля формы и ключи API

Для API, принимающего `application/x-www-form-urlencoded`, выберите `body.type=form`. Укажите от 1 до 64 полей. Допустимы строки, числа, логические значения, `$cel` и `$secret`. Движок сам задаёт `Content-Type` и кодирует значения. Готовое тело ограничено 1 МиБ.

```json
{
  "method": "POST",
  "url": "https://ai.example.org/generate",
  "body": {
    "type": "form",
    "value": {
      "client_secret": {"$secret": "ai_key"},
      "prompt": {"$cel": "steps.ask.result.text"}
    }
  },
  "response": {"type": "json"},
  "on": {"success": "reply", "error": "failed"}
}
```

Сохраните ключ от имени владельца через `PUT /api/workflow-engine/services/{serviceId}/http-credentials` для того же HTTPS-адреса без пути, например `https://ai.example.org`. Передайте `origin` и объект `values` с именем ключа и значением. Для хранилища требуется `WORKFLOW_HTTP_ENCRYPTION_KEY`. В графе оставьте только ссылку. Для ключей в теле запроса используйте этот API, автоматический сбор таких полей в интерфейсе копилота не добавлялся.

- В `http` ссылки доступны в `headers`, `query`, в том числе как `{"key":{"$secret":"ai_key"}}`, в значениях вложенного JSON, в `form` и в `body.value.fields` при `body.type=multipart`. В `poll_http` доступны `request.headers` и `request.query`. Можно задать `prefix`, например `"Bearer "`. Путь и ID файлов не принимают секреты. Значения из CEL повторно не интерпретируются.
- Используйте ключ в query только по требованию API. URL может попасть в журналы провайдера и промежуточных узлов. Для ответов JSON и текста движок маскирует строки с известным значением ключа или его URL-кодировкой. Это не защищает от преобразования ключа провайдером. Кэширования OAuth-токенов нет. Токен, выданный в успешном ответе, может сохраниться в состоянии запуска.

### Обработка ошибок провайдера

При HTTP 4xx или 5xx переход `on.error` получает `result.status`, краткое `result.error` и при наличии `result.body` с JSON или UTF-8 текстом до 64 КиБ. Например, для ответа `{"code":"quota_exceeded"}` проверьте `steps.generate.result.body != null && steps.generate.result.body.code == "quota_exceeded"`, если API гарантирует такую структуру. Для HTML, бинарных данных, слишком большого или нечитаемого ответа тело остаётся `null`. В JSON ошибки маскируются типовые поля с паролями и токенами. Не выводите весь ответ пользователю. Редиректы HTTP-блока остаются ошибками без тела.

### Ретраи и ожидание внешнего задания

Для повтора запроса задайте `"retry": {"max_attempts": 3, "delay_ms": 500}`. Счёт включает первую попытку, `timeout_ms` применяется к каждой попытке. По умолчанию блок выполняет один запрос. При разрешённых повторах он повторяет временную сетевую ошибку, таймаут или HTTP 408, 429, 500, 502, 503, 504. Блок учитывает `Retry-After` в пределах общего 20-секундного бюджета HTTP-вызовов от первого запроса до следующего ожидания или завершения. Для POST и PATCH включите `retry.allow_non_idempotent`, если операцию можно повторить. Если API поддерживает дедупликацию, передайте стабильный идентификатор способом, предусмотренным этим API. В результате `attempts` показывает число выполненных попыток.

Для асинхронного задания направьте `on.success` блока, создавшего задание, в `poll_http`. Первый GET запланирован сразу после сохранения запуска. Между проверками запуск находится в `waiting_http`. Движок хранит время следующей проверки и дедлайн в PostgreSQL. Воркер резервирует проверку на ограниченное время и выполняет HTTP-запрос вне транзакции. После сбоя проверка снова доступна по истечении резерва. Временная ошибка переносит проверку на следующий интервал. При ответе 2xx блок проверяет `failure_when`, затем `success_when`. Следующий шаг читает последний HTTP-ответ из `steps.<id>.result.body` и число проверок из `steps.<id>.result.checks`.

Пример метаданных для запроса статуса задания, созданного блоком `submit`.

```json
{
  "request": {
    "url": "https://example.org/api/jobs/{id}",
    "path_params": { "id": { "$cel": "steps.submit.result.body.id" } },
    "response": { "type": "json" }
  },
  "interval_ms": 2000,
  "deadline_ms": 120000,
  "success_when": "response.body.status == 'completed'",
  "failure_when": "response.body.status == 'failed'",
  "on": { "success": "deliver", "error": "unavailable", "timeout": "unavailable" }
}
```

## Оплата через ЮKassa

В карточке сервиса откройте **Оплата**. Введите `shopId`, секретный ключ магазина и HTTPS-адрес, куда вернётся покупатель. `s1-sales` подтверждает магазин через `GET /v3/me` и сохраняет подключение для текущих `serviceId`, владельца и режима. Для ручной проверки через ЮKassa нужны реквизиты её тестового магазина. При возврате покупателя на сайт сценарий всё ещё ждёт подтверждения.

В UI есть готовый сценарий заказа. Блок `create_invoice` передаёт в `s1-sales` сумму в RUB, идентификаторы сервиса, запуска и клиента диалога. Сервис создаёт платёж через `POST /v3/payments`. В `send_message.text` передайте `{"ref":"order.invoice.result.paymentUrl"}`, а в `wait_payment.paymentId` — `{"ref":"order.invoice.result.paymentId"}`. Подставьте ID вашего блока вместо `order.invoice`. Для старого графа подключите магазин в карточке сервиса и удалите старые поля подключения перед повторной публикацией.

| Вызов | Доступ |
| --- | --- |
| `PUT /api/sales/services/{serviceId}/connection`, `GET` по тому же адресу | Владелец с сессией `s1_token` |
| `GET /api/sales/payments?serviceId=…&clientId=…`, `GET /api/sales/payments/{paymentId}` | Владелец. Фильтр по клиенту необязателен |
| `POST /api/sales/payments/{paymentId}/refunds` | Владелец. Полный возврат, заголовок `Idempotency-Key` с UUID |
| `POST /api/sales/payments` | Движок через ClusterIP с сервисным токеном. HTTPRoute исключает этот метод создания |
| `POST /api/sales/webhooks/yookassa/{connectionId}` | Внешние уведомления. Поставьте этот адрес в кабинете ЮKassa для `payment.succeeded`, `payment.canceled` и `refund.succeeded` |
| `POST /api/workflow-engine/payments/{runId}` | `s1-sales` через ClusterIP с отдельным сервисным токеном |

После вебхука или по таймеру сервис сверяет платёж с ЮKassa через `GET /v3/payments/{id}`. PostgreSQL хранит связь с запуском и клиентом, сумму, ссылку, статус, возврат и очередь доставки результата. Повторы используют сохранённые ключи идемпотентности. При неоднозначном создании сервис повторяет тот же запрос в пределах 23 часов. По истечении этого окна платёж или возврат в состоянии `creating` требует ручной сверки.

Kubernetes раз в минуту запускает `s1-sales reconcile`. Команда завершается при пустой очереди, после 100 пар проверок (платёж и возврат) или по таймауту 45 секунд. PostgreSQL хранит расписание каждой записи.

В разделе **Оплата** владелец видит подтверждённые платежи, для которых движок ещё не принял событие. После исчерпания попыток и истечения последнего интервала устраните причину сбоя, обновите список и нажмите **Возобновить доставку**. Движок получит прежний идентификатор события. Во время возврата и после него эта кнопка недоступна. После приёма события проверяйте выполнение заказа по идентификатору запуска.

Повторная команда запуска в личном диалоге сохраняет текущий заказ. Если счёт ожидает оплаты и срок следующей сверки ещё не наступил, клиент получает его описание, сумму и ссылку. После подтверждения платежа или отмены бот сообщает известный результат. В групповой чат при повторе команды детали счёта не отправляются.

Успешный ответ `pending` сбрасывает счётчик ошибок. Через семь суток с создания очередная сверка при ответе `pending` отключает дальнейший опрос этой записи. Позднее уведомление ЮKassa может назначить новую проверку. Периодический опрос охватывает как платежи, так и возвраты.

**Выгрузка для аналитики.** Примените миграцию `V0_0_18__sales_payment_details.sql` до обновления сервисов. Добавление вычисляемых колонок с хранением переписывает таблицу платежей. При планировании учитывайте время блокировки. В `sales.payment_analytics` одна строка соответствует одной попытке платежа. Для анализа боевых оплат с известными возвратами используйте, например, такой запрос

```sql
select service_id, currency, count(*) as payments,
       sum(amount) as captured, sum(coalesce(refunded_amount, 0)) as refunded,
       sum(amount - coalesce(refunded_amount, 0)) as after_refunds
from sales.payment_analytics
where not test and status = 'succeeded'
group by service_id, currency;
```

`amount` и `currency` берутся из исходного запроса, включая старые записи. При сверке требуется точное совпадение обеих величин с ответом ЮKassa. Сумма выставленного счёта сама по себе не подтверждает оплату. Для старых записей без повторной сверки новые сведения провайдера остаются `null`. Время последней сохранённой проверки указано в `verified_at`, время списания у провайдера — в `captured_at`.

`refundable`, `income_amount` и регистрация чека отражают состояние на момент ответа. `refunded_amount` учитывает подтверждённый полный возврат через сервис один раз, даже если его сумма уже была в ответе о платеже. Возвраты во внешнем кабинете после последней сверки могут отсутствовать. Для сверки с выпиской учитывайте это ограничение. Для сопоставления с участником и диалогом соедините выгрузку с `workflow.runs` по `run_id = id`, `service_id` и `client_id`. Один диалог может содержать несколько сборов.

**Настройки запуска.** Примените миграции, затем задайте переменные в Vault:

- `uno/<namespace>/s1-sales`: `DATABASE_URL`, `SALES_ENCRYPTION_KEY` (32 случайных байта в Base64 для AES-GCM), `SALES_API_TOKEN`, `ENGINE_PAYMENT_EVENT_TOKEN` (два разных случайных секрета минимум по 32 символа), `SALES_MODE` (`test` или `live`), `OWNERS_URL`, `ENGINE_URL`, `YOOKASSA_API_URL`, `AUTH_COOKIE_NAME`, `SALES_INVOICE_TIMEOUT`, `SALES_WORKER_MAX_ATTEMPTS`.
- `uno/<namespace>/s1-workflow-engine`: `DATABASE_URL`, `RABBITMQ_URL`, `RABBITMQ_INBOUND_QUEUE`, `DIALOGS_URL`, `SALES_URL`, `SALES_API_TOKEN`, `ENGINE_PAYMENT_EVENT_TOKEN`, `SALES_INVOICE_TIMEOUT`, `SALES_INVOICE_MAX_ATTEMPTS`, `SALES_INVOICE_RETRY_DELAY`.

Для продакшена также требуется аутентификация маршрутов редактирования графа и запуска сценария, которые сейчас используют временный параметр `userId`.

Параметры оплаты и интеграций (в Kubernetes задаются через Vault):

| Параметр | По умолчанию | Назначение |
| --- | --- | --- |
| `YOOKASSA_API_URL` | `https://api.yookassa.ru/v3` | Базовый URL API ЮKassa. |
| `AUTH_COOKIE_NAME` | `s1_token` | Имя cookie сессии владельца при проверке через `s1-owners`. |
| `RABBITMQ_INBOUND_QUEUE` | `s1.dialogs.inbound` | Очередь входящих сообщений для `s1-workflow-engine`. |
| `SALES_INVOICE_TIMEOUT` | `10m` | Общий бюджет создания счёта в движке, включая повторы и паузы. Запрос создания платежа в ЮKassa также ограничен этим временем. Более ранняя отмена родительского запроса прерывает операцию. |
| `SALES_INVOICE_MAX_ATTEMPTS` | `2` | Число попыток движка, включая первую. Значение `1` отключает повторы. Все попытки используют один ключ идемпотентности. |
| `SALES_INVOICE_RETRY_DELAY` | `250ms` | Пауза после временного сбоя. Больший интервал из `Retry-After` учитывается в пределах общего бюджета. |
| `SALES_WORKER_MAX_ATTEMPTS` | `8` | Лимит последовательных неудачных фоновых попыток для одного платежа или возврата. |

Сервис оплаты проверяет сессию через `GET /api/owners/context`, а текущего владельца сервиса — через `GET /api/owners/service?id=…`. При передаче сервиса прежнее подключение магазина недоступно новому владельцу. Для проверки границы доступа в интеграционном тесте можно дополнительно задать `TEST_SALES_DATABASE_URL` для роли с доступом только к схеме `sales` той же тестовой базы.

**Проверка в WSL.** Сгенерируйте API командой `python3 api/build.py --langs go ts`. В отдельной тестовой PostgreSQL примените все миграции и задайте её DSN в `TEST_DATABASE_URL`. Из каталога `modules/scenario` выполните `go test -count=1 -v ./internal/sales -run TestPaymentFlow`. Тест запускает валидатор, движок и сервис оплаты по HTTP, использует локальные имитаторы ЮKassa и проверки сессии. Для ручного прогона с тестовым магазином запустите `go run ./s1-sales` вместе с движком и сервисом владельцев, откройте полученную ссылку и оплатите тестовой картой. Для локальной сверки выполните `go run ./s1-sales reconcile` с теми же переменными окружения. Публичный адрес для такого прогона не требуется.
