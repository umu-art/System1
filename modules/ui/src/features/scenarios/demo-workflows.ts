import supportExample from '../../../../../docs/workflow/support.component.json'
import type { WorkflowBlockDto } from 's1-ui-api'

export interface DemoWorkflowTemplate {
  id: string
  name: string
  commandBadge: string
  description: string
  blocks: WorkflowBlockDto[]
}

export const DEMO_WORKFLOW_TEMPLATES: DemoWorkflowTemplate[] = [
  {
    id: 'echo',
    name: 'Эхо-диалог',
    commandBadge: '/echo',
    description:
      'Простой диалоговый сценарий: принимает /echo, запрашивает текст у пользователя и возвращает его обратно.',
    blocks: [
      {
        id: 'echo.start',
        type: 'command',
        metadata: JSON.stringify({
          command: '/echo',
          scope: 'entry',
          next: 'echo.prompt',
        }),
      },
      {
        id: 'echo.prompt',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Напишите любое сообщение — я повторю его в ответ.',
          next: 'echo.wait',
        }),
      },
      {
        id: 'echo.wait',
        type: 'wait_message',
        metadata: JSON.stringify({
          scope: 'run',
          saveAs: 'text',
          priority: 10,
          resetAfterReceive: true,
          next: 'echo.reply',
        }),
      },
      {
        id: 'echo.reply',
        type: 'send_message',
        metadata: JSON.stringify({
          text: { ref: 'echo.wait.result.text' },
        }),
      },
    ],
  },
  {
    id: 'support-component',
    name: 'Обращение в поддержку',
    commandBadge: '/support',
    description: 'Вложенный вопрос собирает описание обращения. Заглушка передачи ведёт в ветку ошибки.',
    blocks: supportExample.map(b => ({ ...b, metadata: JSON.stringify(b.metadata) })),
  },
  {
    id: 'voice',
    name: 'Озвучка текста /voice',
    commandBadge: '/voice',
    description:
      'Запрашивает текст 5–200 символов, проверяет длину через condition и генерирует аудио через generate_audio.',
    blocks: [
      {
        id: 'voice.start',
        type: 'command',
        metadata: JSON.stringify({
          command: '/voice',
          scope: 'entry',
          next: 'voice.prompt',
        }),
      },
      {
        id: 'voice.prompt',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Пришлите текст для озвучки. Подойдёт от 5 до 200 символов.',
          next: 'voice.wait_text',
        }),
      },
      {
        id: 'voice.wait_text',
        type: 'wait_message',
        metadata: JSON.stringify({
          saveAs: 'text',
          priority: 10,
          resetAfterReceive: true,
          next: 'voice.check_length',
        }),
      },
      {
        id: 'voice.check_length',
        type: 'condition',
        metadata: JSON.stringify({
          cases: [
            {
              predicate: 'lt',
              ref: 'input.text',
              transform: 'length',
              value: 5,
              next: 'voice.retry',
            },
            {
              predicate: 'gt',
              ref: 'input.text',
              transform: 'length',
              value: 200,
              next: 'voice.retry',
            },
          ],
          default: 'voice.generate',
        }),
      },
      {
        id: 'voice.retry',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Длина текста должна быть от 5 до 200 символов. Пришлите другой текст.',
          next: 'voice.wait_text',
        }),
      },
      {
        id: 'voice.generate',
        type: 'generate_audio',
        metadata: JSON.stringify({
          model: 'tts-example',
          input: [{ type: 'text', value: { ref: 'voice.wait_text.result.text' } }],
          next: 'voice.deliver',
          onError: 'voice.failed',
        }),
      },
      {
        id: 'voice.deliver',
        type: 'send_message',
        metadata: JSON.stringify({
          media: { ref: 'voice.generate.result' },
        }),
      },
      {
        id: 'voice.failed',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Озвучить текст не удалось. Чтобы попробовать ещё раз, отправьте /voice.',
        }),
      },
    ],
  },
  {
    id: 'order',
    name: 'Оплата заказа /order',
    commandBadge: '/order',
    description:
      'Выставляет счёт через create_invoice, отправляет ссылку на оплату и ждёт исход в wait_payment.',
    blocks: [
      {
        id: 'order.start',
        type: 'command',
        metadata: JSON.stringify({
          command: '/order',
          scope: 'entry',
          next: 'order.invoice',
        }),
      },
      {
        id: 'order.invoice',
        type: 'create_invoice',
        metadata: JSON.stringify({
          shopId: 'demo-shop',
          secretKey: 'demo-secret',
          amount: { value: '490.00', currency: 'RUB' },
          returnUrl: 'https://example.com/payment/return',
          description: 'Оплата заказа System1',
          next: 'order.send_link',
          onError: 'order.invoice_failed',
        }),
      },
      {
        id: 'order.send_link',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Счёт на 490.00 RUB создан. Перейдите к оплате по кнопке ниже:',
          buttons: [
            {
              text: 'Оплатить заказ',
              url: { ref: 'order.invoice.result.paymentUrl' },
            },
          ],
          next: 'order.wait_payment',
        }),
      },
      {
        id: 'order.wait_payment',
        type: 'wait_payment',
        metadata: JSON.stringify({
          paymentId: { ref: 'order.invoice.result.paymentId' },
          onSucceeded: 'order.paid',
          onCanceled: 'order.canceled',
        }),
      },
      {
        id: 'order.paid',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Оплата подтверждена! Спасибо за заказ.',
        }),
      },
      {
        id: 'order.canceled',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Оплата отменена. Чтобы оформить заново, отправьте /order.',
        }),
      },
      {
        id: 'order.invoice_failed',
        type: 'send_message',
        metadata: JSON.stringify({
          text: 'Не удалось выставить счёт. Попробуйте позже.',
        }),
      },
    ],
  },
]

export type ParsedBlockMeta = Record<string, unknown>

export interface BlockTransition {
  label: string
  kind: 'next' | 'onError' | 'default' | 'onSucceeded' | 'onCanceled' | 'cases'
  targetId: string
}

export function parseBlockMetadata(raw: string): {
  parsed: ParsedBlockMeta | null
  parseError?: string
} {
  if (!raw.trim()) return { parsed: {} }
  try {
    const val: unknown = JSON.parse(raw)
    if (val && typeof val === 'object' && !Array.isArray(val)) {
      return { parsed: val as ParsedBlockMeta }
    }
    return { parsed: null, parseError: 'metadata должен быть JSON-объектом' }
  } catch (err) {
    return {
      parsed: null,
      parseError: err instanceof Error ? err.message : 'Некорректный JSON',
    }
  }
}

export function isEntryBlock(block: WorkflowBlockDto): boolean {
  const { parsed } = parseBlockMetadata(block.metadata)
  if (!parsed) return false
  if (block.type === 'command') return parsed.scope === 'entry'
  if (block.type === 'wait_message') return parsed.scope === 'entry'
  return false
}

export function isRunnableFallbackBlock(block: WorkflowBlockDto): boolean {
  if (isEntryBlock(block)) return true
  return block.type === 'wait_message'
}

export function extractBlockTransitions(meta: ParsedBlockMeta | null): BlockTransition[] {
  if (!meta) return []
  const transitions: BlockTransition[] = []
  for (const [port, target] of Object.entries(meta.on ?? {})) {
    if (typeof target === 'string') transitions.push({ label: port, kind: 'cases', targetId: target })
  }
  for (const port of ['conflict', 'invalid'] as const) {
    if (typeof meta[port] === 'string') transitions.push({ label: port, kind: 'onError', targetId: meta[port] })
  }

  if (typeof meta.next === 'string' && meta.next) {
    transitions.push({ label: 'next', kind: 'next', targetId: meta.next })
  }

  if (Array.isArray(meta.cases)) {
    meta.cases.forEach((c, idx) => {
      if (c && typeof c === 'object' && typeof (c as Record<string, unknown>).next === 'string') {
        const branch = c as Record<string, unknown>
        const targetId = branch.next as string
        const pred = typeof branch.expr === 'string' ? branch.expr : typeof branch.predicate === 'string' ? branch.predicate : `#${idx + 1}`
        const val = branch.value !== undefined ? String(branch.value) : ''
        transitions.push({
          label: `cases[${idx + 1}] ${pred}${val ? ` ${val}` : ''}`,
          kind: 'cases',
          targetId,
        })
      }
    })
  }

  if (typeof meta.default === 'string' && meta.default) {
    transitions.push({ label: 'default', kind: 'default', targetId: meta.default })
  }
  if (typeof meta.onSucceeded === 'string' && meta.onSucceeded) {
    transitions.push({ label: 'onSucceeded', kind: 'onSucceeded', targetId: meta.onSucceeded })
  }
  if (typeof meta.onCanceled === 'string' && meta.onCanceled) {
    transitions.push({ label: 'onCanceled', kind: 'onCanceled', targetId: meta.onCanceled })
  }
  if (typeof meta.onError === 'string' && meta.onError) {
    transitions.push({ label: 'onError', kind: 'onError', targetId: meta.onError })
  }

  return transitions
}

export function orderWorkflowBlocks(blocks: WorkflowBlockDto[]): WorkflowBlockDto[] {
  if (blocks.length <= 1) return blocks

  const byId = new Map<string, WorkflowBlockDto>(blocks.map((b) => [b.id, b]))
  const inDegree = new Map<string, number>(blocks.map((b) => [b.id, 0]))
  const adj = new Map<string, string[]>()

  for (const b of blocks) {
    const { parsed } = parseBlockMetadata(b.metadata)
    const targets = extractBlockTransitions(parsed).map((t) => t.targetId)
    adj.set(b.id, targets)
    for (const target of targets) {
      if (byId.has(target)) {
        inDegree.set(target, (inDegree.get(target) ?? 0) + 1)
      }
    }
  }

  const strictEntries = blocks.filter(isEntryBlock)
  const waitEntries = blocks.filter((b) => b.type === 'wait_message')
  const zeroInDegree = blocks.filter((b) => (inDegree.get(b.id) ?? 0) === 0)

  const seeds: WorkflowBlockDto[] =
    strictEntries.length > 0
      ? strictEntries
      : waitEntries.length > 0
        ? waitEntries
        : zeroInDegree.length > 0
          ? zeroInDegree
          : [blocks[0]]

  const visited = new Set<string>()
  const ordered: WorkflowBlockDto[] = []
  const queue: string[] = seeds.map((s) => s.id)

  while (queue.length > 0) {
    const id = queue.shift()!
    if (visited.has(id)) continue
    const block = byId.get(id)
    if (!block) continue
    visited.add(id)
    ordered.push(block)
    for (const nextId of adj.get(id) ?? []) {
      if (!visited.has(nextId) && byId.has(nextId)) {
        queue.push(nextId)
      }
    }
  }

  for (const b of blocks) {
    if (!visited.has(b.id)) {
      ordered.push(b)
    }
  }

  return ordered
}

export function summarizeEntryTriggers(blocks: WorkflowBlockDto[]): string[] {
  const triggers: string[] = []
  for (const b of blocks) {
    const { parsed } = parseBlockMetadata(b.metadata)
    if (!parsed) continue
    if (b.type === 'command' && parsed.scope === 'entry' && typeof parsed.command === 'string') {
      triggers.push(parsed.command)
    } else if (b.type === 'wait_message' && parsed.scope === 'entry') {
      triggers.push('wait_message (entry)')
    }
  }
  return triggers
}
