import { same, type GraphData, type Surface } from './lifecycle.ts'

type Result = 'changed' | 'refused' | 'offline' | 'unknown' | 'confirmed' | 'identical'
type Transport = {
  read: (id: string) => Promise<GraphData | null>
  write: (id: string, blocks: GraphData) => Promise<'ok' | 'refused' | 'unknown'>
}

// The endpoint replaces one graph and validates service-wide constraints in the
// same transaction. The pre-read catches visible changes but is not an atomic lock.
export async function publishOne(row: Surface, api: Transport): Promise<Result> {
  if (!row.draft || row.unavailable || row.unfinished) return 'refused'
  const desired = row.draft.blocks
  let current: GraphData | null
  try {
    current = await api.read(row.id)
  } catch {
    return 'offline'
  }
  if (same(current, desired)) return 'identical'
  if (!same(row.live, current) || !same(row.draft.base, current)) return 'changed'
  try {
    const result = await api.write(row.id, desired)
    if (result === 'refused') return 'refused'
    if (result === 'ok') return 'confirmed'
  } catch {
    // The write may have succeeded even if its response was lost.
  }
  try {
    if (same(await api.read(row.id), desired)) return 'confirmed'
  } catch {
    // Leave the draft recoverable. Never repeat the PUT automatically.
  }
  return 'unknown'
}

// Validation errors may echo a request or expression. Map the known cases
// and link only to a step present in this exact candidate.
export function rejection(
  status: number,
  body: unknown,
  blocks: GraphData,
  locale: 'ru' | 'en',
): { message: string; step?: string } {
  const t = (ru: string, en: string) => (locale === 'ru' ? ru : en)
  if (status === 401 || status === 403 || status === 404)
    return {
      message: t(
        'Нет доступа к публикации этого сценария.',
        'You do not have access to publish this workflow.',
      ),
    }
  if (status === 409)
    return {
      message: t(
        'Сценарий принадлежит другому сервису.',
        'Another service already uses this workflow ID. Nothing replaced.',
      ),
    }
  const error = body as { error?: unknown; message?: unknown } | null
  const text =
    error?.error === 'VALIDATION_ERROR' && typeof error.message === 'string' ? error.message : ''
  const command = /^Duplicate entry command "(\/[a-z0-9_]{1,32})" in this service$/.exec(text)?.[1]
  if (command)
    return {
      message: command + t(' уже запускает другой сценарий.', ' already starts another workflow.'),
    }
  if (text === 'Duplicate wait_message entry in this service')
    return {
      message: t(
        'Вход по сообщению уже занят в сервисе.',
        'An incoming message already starts another workflow.',
      ),
    }
  const match = /^(?:[Bb]lock|Duplicate block id) "([^"]+)"/.exec(text)
  const step = blocks.find((b) => b.id === match?.[1])?.id
  if (step) {
    const detail = text.includes('in the service payment settings')
      ? t(
          'Проверьте подключение платежей в настройках сервиса.',
          'Check payment settings for this service.',
        )
      : text.includes('references missing block')
        ? t('Переход ведёт в отсутствующий шаг.', 'A transition points to a missing step.')
        : text.includes('has unknown type')
          ? t(
              'Сервер не поддерживает этот тип шага.',
              'The server does not support this step type.',
            )
          : t('Сервер отклонил настройки шага.', 'The server rejected these step settings.')
    return { message: detail, step }
  }
  return {
    message: t(
      'Не удалось опубликовать сценарий. Проверьте настройки блоков.',
      'Release rejected. Check the step settings and conditions.',
    ),
  }
}
