# API сервисов platform

Один документ на один метод API. Имя файла — `operationId` в kebab-case, папка — сервис.

## s1-dialogs

| Метод | Путь | Что делает | Статус |
|---|---|---|---|
| [`createClient`](s1-dialogs/create-client.md) | `POST /api/dialogs/client` | Создать клиента | реализован |
| [`updateClient`](s1-dialogs/update-client.md) | `PUT /api/dialogs/client` | Синхронизировать данные клиента с платформой | не реализован |
| [`getClient`](s1-dialogs/get-client.md) | `GET /api/dialogs/client` | Получить клиента сервиса | реализован |
| [`listClients`](s1-dialogs/list-clients.md) | `GET /api/dialogs/client/list` | Получить клиентов сервиса | не реализован |
| [`blockClient`](s1-dialogs/block-client.md) | `POST /api/dialogs/client/block` | Заблокировать клиента в сервисе | не реализован |
| [`unblockClient`](s1-dialogs/unblock-client.md) | `POST /api/dialogs/client/unblock` | Разблокировать клиента в сервисе | не реализован |
| [`createDialog`](s1-dialogs/create-dialog.md) | `POST /api/dialogs/dialog` | Создать диалог с клиентом | реализован, только личные диалоги |
| [`getDialog`](s1-dialogs/get-dialog.md) | `GET /api/dialogs/dialog` | Получить диалог сервиса | не реализован |
| [`deleteDialog`](s1-dialogs/delete-dialog.md) | `DELETE /api/dialogs/dialog` | Удалить диалог сервиса | не реализован |
| [`listDialogs`](s1-dialogs/list-dialogs.md) | `GET /api/dialogs/dialog/list` | Получить диалоги сервиса | не реализован |
| [`markDialogClientBlocked`](s1-dialogs/mark-dialog-client-blocked.md) | `POST /api/dialogs/dialog/client-blocked` | Отметить, что клиент заблокировал бота | не реализован |
| [`markDialogClientUnblocked`](s1-dialogs/mark-dialog-client-unblocked.md) | `POST /api/dialogs/dialog/client-unblocked` | Отметить, что клиент разблокировал бота | не реализован |
| [`removeDialogs`](s1-dialogs/remove-dialogs.md) | `POST /api/dialogs/dialog/remove-batch` | Удалить диалоги удалённого канала | не реализован |
| [`createMessage`](s1-dialogs/create-message.md) | `POST /api/dialogs/message` | Сохранить сообщение диалога | реализован |
| [`getMessage`](s1-dialogs/get-message.md) | `GET /api/dialogs/message` | Получить сообщение | не реализован |
| [`listMessages`](s1-dialogs/list-messages.md) | `GET /api/dialogs/message/list` | Получить сообщения сервиса | не реализован |
| [`reportMessageDelivery`](s1-dialogs/report-message-delivery.md) | `POST /api/dialogs/message/delivery` | Сообщить результат отправки ответа | не реализован |
| [`takeMessage`](s1-dialogs/take-message.md) | `POST /api/dialogs/message/take` | Взять сообщение клиента в обработку | реализован |
| [`markMessageProcessed`](s1-dialogs/mark-message-processed.md) | `POST /api/dialogs/message/processed` | Отметить сообщение клиента обработанным | реализован |

## s1-channels-gateway

| Метод | Путь | Что делает | Статус |
|---|---|---|---|
| [`createChannel`](s1-channels-gateway/create-channel.md) | `POST /api/channels-gateway/channel` | Подключить сервис к боту | не реализован |
| [`getChannel`](s1-channels-gateway/get-channel.md) | `GET /api/channels-gateway/channel` | Получить канал | не реализован |
| [`updateChannel`](s1-channels-gateway/update-channel.md) | `PUT /api/channels-gateway/channel` | Заменить токен бота | не реализован |
| [`deleteChannel`](s1-channels-gateway/delete-channel.md) | `DELETE /api/channels-gateway/channel` | Отключить бота от сервиса | не реализован |
| [`listChannels`](s1-channels-gateway/list-channels.md) | `GET /api/channels-gateway/channel/list` | Получить каналы сервиса | не реализован |

## s1-owners

| Метод | Путь | Что делает | Статус |
|---|---|---|---|
| [`getService`](s1-owners/get-service.md) | `GET /api/owners/service` | Получить сервис | не реализован |
