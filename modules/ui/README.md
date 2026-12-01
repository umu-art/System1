# ui

Веб-консоль управления платформой System1 (`s1-ui`). Владелец — Павел. React 19, TypeScript, Vite 8, Tailwind CSS v4.

Клиент API генерируется из контрактов `api/src` в пакет `s1-ui-api` (`api/build/ts-s1-ui-api`). В образ уходит собранная статика, её раздаёт nginx (`iac/images/s1-ui`).

## Структура `src/`

- `components/ui/` — базовые примитивы (`Button`, `Card`, `Badge`, `SlideOverDrawer`, `Modal`, `ConfirmDialog`, `CopyChip`, `JsonViewer`, `SegmentedTabs`, `EmptyState`, `ErrorBoundary`).
- `components/layout/` — оболочка `AppShell` (навигация по платформе и активному сервису, переключатель сервисов, тема).
- `components/s1/` — прикладные компоненты (`System1Logo`, нижний `DebugLogDrawer`).
- `features/` — лениво загружаемые разделы: `owners`, `services`, `channels`, `clients`, `dialogs`, `copilot`.
- `lib/` — API-клиент и перехватчик логов (`api.ts`, `debug-log.ts`), фабрика ключей React Query (`query-keys.ts`), состояние оболочки (`app-state.tsx`), стор Копилота (`copilot-store.ts`), тема и утилиты (`theme.tsx`, `utils.ts`).

## Запуск и проверка

```bash
python ../../api/build.py --langs ts
npm ci
npm run dev
npm run typecheck
npm run build
```

Запросы на `/api` dev-сервер проксирует на `VITE_API_TARGET` (по умолчанию `https://stage.system1.pro`).
