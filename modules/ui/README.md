# System1 UI

`s1-ui` — веб-интерфейс System1 на React и TypeScript. Владелец модуля — Павел.

## Локальный запуск

Нужны Node.js 22.12+ и [инструменты для генерации клиента API](../../api/README.md#сборка).

**По умолчанию локальный UI работает с общим stage** (`https://stage.system1.pro`). Чтобы подключить другой API, задайте `VITE_API_TARGET` перед запуском Vite. Настройки прокси — в [vite.config.ts](vite.config.ts).

Начните в корне репозитория.

```bash
python3 api/build.py --langs ts
cd modules/ui
npm ci
npm run dev
```

Первая команда собирает локальную зависимость `s1-ui-api`. Повторите её после изменения [контрактов API](../../api/src/).

## Интерфейсы

Добавьте нужный путь к адресу из вывода Vite. Переключаться между версиями можно и в меню профиля.

| Интерфейс | Путь | Точка входа |
| --- | --- | --- |
| Studio | `/app` | [src/studio/Studio.tsx](src/studio/Studio.tsx) |
| Прежний | `/dashboard?ui=legacy` | [src/App.tsx](src/App.tsx) |

Выбор версии и возврат после [входа](src/features/auth/) обрабатывает [src/Root.tsx](src/Root.tsx). Маршруты Studio определены в [src/studio/routes.ts](src/studio/routes.ts).

## Проверка

В каталоге `modules/ui` выполните `npm test` и `npm run build`. Для проверки типов без сборки используйте `npm run typecheck`.
