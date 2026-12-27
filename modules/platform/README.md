# platform

Технический скелет ядра: API-шлюз, пользователи, диспетчер, знания, диалоги, шлюз каналов, LLM-шлюз. Владелец — Пётр. Go.

Сервисы: `s1-dialogs` (шаблон группы), `s1-channels-gateway`, `s1-owners` и `s1-files`. Один `go.mod` на все сервисы группы, код из контрактов подключается через `replace`, код store генерирует sqlc. Как устроен сервис — в [rules.md](rules.md).

## Запуск

Нужны Go 1.25, Docker и всё, что требует `api/build.py`.

```bash
make gen
make seed
make run
curl localhost:8080/readyz
curl localhost:8081/readyz
curl localhost:8082/readyz
curl localhost:8083/readyz
```

`make gen` генерирует код из контрактов и sqlc, его нужно запускать после изменения контрактов, миграций или запросов sqlc.

`make run` поднимает Postgres, RabbitMQ и RustFS, применяет миграции и запускает все сервисы. Один сервис запускается через `make run-dialogs`, `make run-gateway`, `make run-owners` или `make run-files`.

## Проверки

```bash
make check
```

`make check` запускает `vet`, `lint` и `go test ./...`. Тестам не нужны Docker, база и другие сервисы: их подменяют фейки.

## Переменные

| Переменная | По умолчанию | Что это |
|---|---|---|
| `PORT` | `8080` | Порт HTTP-сервера, `make run` даёт `s1-dialogs` порт `8080`, `s1-channels-gateway` — `8081`, `s1-owners` — `8082`, `s1-files` — `8083` |
| `S1_ENV` | `local` | Окружение |
| `LOG_LEVEL` | `info` | Уровень логов: `debug`, `info`, `warn`, `error`, на `debug` виден путь каждого сообщения |
| `DATABASE_URL` | — | Строка подключения к Postgres, обязательная |
| `RABBITMQ_URL` | — | Строка подключения к RabbitMQ для `s1-dialogs` и `s1-channels-gateway`, обязательная |
| `DIALOGS_URL` | — | Адрес сервиса диалогов для `s1-channels-gateway`, обязательная |
| `FILES_URL` | — | Адрес файлового сервиса для `s1-channels-gateway`, обязательная |
| `CHANNEL_TOKEN_KEY` | — | Ключ шифрования токенов ботов для `s1-channels-gateway`, 32 байта в base64, обязательная |
| `INBOX_WORKERS` | — | Сколько входящих событий один под `s1-channels-gateway` обрабатывает одновременно, обязательная |
| `OUTBOX_WORKERS` | — | Сколько исходящих сообщений один под `s1-channels-gateway` отправляет одновременно, обязательная |
| `PUBLIC_DOMAIN` | — | Домен, на который платформы присылают обновления `s1-channels-gateway`, обязательная |
| `TELEGRAM_RECEIVE_MODE`, `MAX_RECEIVE_MODE` | — | Как `s1-channels-gateway` получает обновления платформы: `webhook` или `polling`, обязательные |
| `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY` | — | Подключение `s1-files` к S3, обязательные |
| `STREAM_TIMEOUT` | — | Сколько `s1-files` может передавать содержимое одного файла, обязательная |
| `MAX_UPLOADS` | — | Сколько файлов `s1-files` одновременно загружает в S3, обязательная |
| `UPLOAD_QUEUE_TIMEOUT` | — | Сколько загрузка в `s1-files` ждёт свободного места, обязательная |
| `JWT_PRIVATE_KEY` | — | Приватный ключ Ed25519, которым `s1-owners` подписывает токены владельцев, 32 байта в base64, обязательная |
| `JWT_PUBLIC_KEY` | — | Публичный ключ Ed25519, которым `s1-channels-gateway`, `s1-dialogs` и `s1-files` проверяют токены владельцев, 32 байта в base64, обязательная |
| `JWT_SECRET` | — | Секрет, которым `s1-owners` подписывает временную cookie `s1_oauth`, обязательная |

Локальные значения лежат в `local.env`, личные — в `.env`.
