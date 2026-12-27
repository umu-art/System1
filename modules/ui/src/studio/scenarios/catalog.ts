import type { WorkflowBlockDto } from 's1-ui-api'
import type { Locale } from '../locale'
import type { BasicKind } from './Primitive'
import type { LargeKind } from './blocks/model'
import { keyOf, metadata, type GraphData } from './lifecycle.ts'

// The editor offers a single action only when the service supports its building blocks.
const requirements: Record<LargeKind | BasicKind, string[]> = {
  command: ['command'],
  wait_message: ['wait_message'],
  send_message: ['send_message'],
  condition: ['condition'],
  set: ['set'],
  question: ['send_message', 'wait_message', 'set_value', 'condition'],
  choice: ['send_message', 'wait_message', 'condition', 'set'],
  checkout: ['create_invoice', 'wait_payment', 'send_message'],
  web: ['http', 'poll_http'],
}

export function canCreate(kind: LargeKind | BasicKind, types?: ReadonlySet<string>) {
  return (
    !!types &&
    Object.hasOwn(requirements, kind) &&
    requirements[kind].every((type) => types.has(type))
  )
}

export function unavailableBlock(
  block: WorkflowBlockDto,
  types: ReadonlySet<string> | undefined,
  locale: Locale,
) {
  // The schema accepts this type, but the executor always returns handoff_unavailable.
  if (block.type === 'handoff_support' && (!types || types.has(block.type))) {
    if (metadata(block).onError)
      return locale === 'ru'
        ? 'Передача сотруднику не подключена. Сценарий всегда идёт по ветке «Ошибка».'
        : 'Staff handoff is unavailable. The workflow always follows the error path.'
    return locale === 'ru'
      ? 'Передача сотруднику не подключена. На этом шаге сценарий завершится с ошибкой.'
      : 'Staff handoff is unavailable. The workflow will fail at this step.'
  }
  if (!types || types.has(block.type)) return
  // Service components use their own type name and a version, not a built-in name.
  const meta = metadata(block)
  if (types.has('component') && (typeof meta.version === 'number' || meta.definition)) return
  return locale === 'ru'
    ? 'Сервис не поддерживает этот блок. Замените или удалите его.'
    : 'The service does not support this block. Replace or remove it.'
}

// The API accepts legacy handoffs. Keep their settings and outgoing routes
// intact, including when a graph edit indirectly rewires a read-only block.
export function changedHandoff(blocks: GraphData, previous: GraphData | null) {
  const originals = new Set(previous?.filter((b) => b.type === 'handoff_support').map(keyOf))
  return blocks.find((b) => b.type === 'handoff_support' && !originals.has(keyOf(b)))
}

export function publicationProblem(
  blocks: GraphData,
  live: GraphData | null,
  types: ReadonlySet<string>,
  locale: Locale,
) {
  const changed = changedHandoff(blocks, live)
  if (changed)
    return {
      blockId: changed.id,
      message:
        locale === 'ru'
          ? 'Блок «Передать сотруднику» нельзя добавлять или менять. Отмените правку или удалите блок.'
          : 'You cannot add or change a staff handoff. Undo the change or remove the block.',
    }
  for (const block of blocks) {
    if (block.type === 'handoff_support' && types.has(block.type)) continue
    const message = unavailableBlock(block, types, locale)
    if (message) return { blockId: block.id, message }
  }
}
