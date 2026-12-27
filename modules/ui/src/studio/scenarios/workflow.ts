import { assignmentOps, assignmentLabels } from './assignment.ts'
import type { WorkflowBlockDto } from 's1-ui-api'
import type { Locale } from '@/studio/locale'

type Values = Record<string, unknown>
type Labels = Record<string, [string, string]>
const types: Labels = {
  command: ['Команда', 'Command'],
  wait_message: ['Дождаться сообщения', 'Wait for message'],
  send_message: ['Отправить сообщение', 'Send message'],
  wait_payment: ['Дождаться оплаты', 'Wait for payment'],
  create_invoice: ['Выставить счёт', 'Create invoice'],
  condition: ['Проверить условие', 'Check condition'],
  set: ['Изменить переменные', 'Update variables'],
  set_value: ['Задать значение', 'Set value'],
  add_value: ['Прибавить значение', 'Add value'],
  http: ['HTTP-запрос', 'HTTP request'],
  poll_http: ['Опрос API', 'Poll API'],
  component: ['Компонент', 'Component'],
  handoff_support: ['Передать сотруднику', 'Hand off to staff'],
}
const kinds = {
  start: ['Начало', 'Start'],
  message: ['Сообщение', 'Message'],
  wait: ['Ожидание', 'Wait'],
  condition: ['Условие', 'Condition'],
  payment: ['Оплата', 'Payment'],
  data: ['Данные', 'Data'],
  request: ['Запрос', 'Request'],
  support: ['Поддержка', 'Support'],
  component: ['Компонент', 'Component'],
}
const kindByType = new Map<string, keyof typeof kinds>([
  ['command', 'wait'],
  ['wait_message', 'wait'],
  ['send_message', 'message'],
  ['wait_payment', 'wait'],
  ['create_invoice', 'payment'],
  ['condition', 'condition'],
  ['set', 'data'],
  ['set_value', 'data'],
  ['add_value', 'data'],
  ['http', 'request'],
  ['poll_http', 'request'],
  ['handoff_support', 'support'],
])
const exits: Labels = {
  next: ['Далее', 'Next'],
  default: ['Иначе', 'Otherwise'],
  onError: ['Ошибка', 'Error'],
  onSucceeded: ['Оплачено', 'Paid'],
  onCanceled: ['Оплата не прошла', 'Payment unsuccessful'],
  invalid: ['Неверное значение', 'Invalid value'],
  conflict: ['Конфликт', 'Conflict'],
}
const httpExits: Labels = {
  success: ['Успешно', 'Success'],
  error: ['Ошибка', 'Error'],
  timeout: ['Тайм-аут', 'Timeout'],
}
const fields: Labels = {
  command: ['Команда', 'Command'],
  text: ['Текст', 'Text'],
  description: ['Описание', 'Description'],
  priority: ['Приоритет', 'Priority'],
  saveAs: ['Сохранить ответ в', 'Save reply to'],
  paymentId: ['Платёж', 'Payment'],
  amount: ['Сумма', 'Amount'],
  fileIds: ['Вложения', 'Attachments'],
  ref: ['Переменная', 'Variable'],
  value: ['Значение', 'Value'],
  version: ['Версия', 'Version'],
  success_when: ['Условие успеха', 'Success condition'],
  failure_when: ['Условие ошибки', 'Failure condition'],
  expect: ['Условие', 'Condition'],
  timeout_ms: ['Тайм-аут, мс', 'Timeout, ms'],
  interval_ms: ['Интервал, мс', 'Interval, ms'],
  deadline_ms: ['Срок ожидания, мс', 'Deadline, ms'],
}

export type Step = {
  id: string
  type: string
  badge?: 'question' | 'choice'
  kind: keyof typeof kinds
  kindLabel: string
  title: string
  entry: string
  hint: string
  attachments?: number | 'list'
  details: { name: string; value: string }[]
  routes: { label: string; target: string; condition?: string; alwaysLabel?: boolean }[]
  invalid: boolean
}

export function attachmentCount(ids: unknown, media?: unknown): Step['attachments'] {
  if (Array.isArray(ids)) return ids.length || undefined
  if (ids && typeof ids === 'object') return 'list'
  return media ? 1 : undefined
}

function data(x: unknown): Values {
  return x && typeof x === 'object' && !Array.isArray(x) ? (x as Values) : {}
}

function str(x: unknown): string {
  if (typeof x === 'string' || typeof x === 'number' || typeof x === 'boolean') return String(x)
  const ref = data(x).ref
  return typeof ref === 'string' ? ref : ''
}

function predicate(row: Values) {
  if (typeof row.expr === 'string') return row.expr
  const op =
    row.predicate === 'eq' ? '=' : row.predicate === 'lt' ? '<' : row.predicate === 'gt' ? '>' : ''
  if (!op) return ''
  const ref = row.transform === 'length' ? 'length(' + str(row.ref) + ')' : str(row.ref)
  return [ref, op, JSON.stringify(row.value)].join(' ')
}

function readStep(block: WorkflowBlockDto, locale: Locale): Step {
  const { id, type } = block
  const lang = locale === 'ru' ? 0 : 1
  const label = (dict: Labels, key: string) => (Object.hasOwn(dict, key) ? dict[key][lang] : key)
  let m: Values = {}
  let invalid = false
  try {
    const parsed: unknown = JSON.parse(block.metadata)
    m = data(parsed)
    invalid = parsed !== m
  } catch {
    invalid = true
  }
  const messageEntry = m.scope === 'entry' && type === 'wait_message'
  const entry = messageEntry
    ? ['Входящее сообщение', 'Incoming message'][lang]
    : m.scope === 'entry' && type === 'command'
      ? str(m.command)
      : ''
  const kind = entry ? 'start' : (kindByType.get(type) ?? 'component')
  const kindLabel = kinds[kind][lang]
  const commandEntry = type === 'command' && !!entry
  const title = commandEntry
    ? label(types, type) + ' ' + entry
    : messageEntry
      ? entry
      : str(data(m.definition).title) || label(types, type)

  // These are the actual routing paths in workflow-blocks.schema.yaml.
  // A button emits a command and never implies a direct graph edge.
  const routes: Step['routes'] = []
  function route(name: string, target: unknown, condition?: string) {
    if (typeof target === 'string' && target) routes.push({ label: name, target, condition })
    else invalid = true
  }
  if (Array.isArray(m.cases))
    m.cases.forEach((item, index) => {
      const row = data(item)
      route(['Ветка ', 'Branch '][lang] + (index + 1), row.next, predicate(row))
    })
  for (const key of Object.keys(exits)) if (key in m) route(label(exits, key), m[key])
  for (const [key, target] of Object.entries(data(m.on))) {
    route(type === 'http' || type === 'poll_http' ? label(httpExits, key) : key, target)
  }

  // Explicit allowlist. Never surface HTTP headers, full URLs, bodies or credential settings.
  const details: Step['details'] = []
  const add = (name: string, value: string) => {
    if (value) details.push({ name, value })
  }
  const amount = data(m.amount)
  const value = str(amount.value)
  const currency = str(amount.currency)
  const price =
    currency === 'RUB' && /^\d+(\.\d+)?$/.test(value)
      ? new Intl.NumberFormat(locale, {
          style: 'currency',
          currency,
          minimumFractionDigits: 0,
        }).format(Number(value))
      : [value, currency].filter(Boolean).join(' ')
  if (type === 'http' || type === 'poll_http') {
    const request = type === 'http' ? m : data(m.request)
    let host = ''
    try {
      host = new URL(str(request.url)).host
    } catch {
      /* A dynamic URL may be unresolved. */
    }
    add(['Запрос', 'Request'][lang], [str(request.method), host].filter(Boolean).join(' '))
  }
  for (const key of Object.keys(fields)) {
    const value = m[key]
    if (key === 'amount') add(label(fields, key), price)
    else if (key === 'command' && commandEntry) continue
    else if (key === 'fileIds') {
      if (Array.isArray(value)) add(label(fields, key), String(value.length))
      else if (str(value)) add(label(fields, key), ['Список файлов', 'File list'][lang])
    } else if (key === 'value' && value === null) add(label(fields, key), 'null')
    else add(label(fields, key), str(value))
  }
  if (Array.isArray(m.assign)) {
    const actions = assignmentLabels((ru, en) => (locale === 'ru' ? ru : en))
    for (const item of m.assign) {
      const row = data(item)
      const operation = assignmentOps.find((op) => op === row.op)
      const title = operation ? actions[operation] : str(row.op)
      const detail =
        operation === 'upsert_by'
          ? row.key
          : operation === 'remove_where' || operation === 'update_where'
            ? row.match
            : row.value
      add(str(row.var), [title, detail === null ? 'null' : str(detail)].filter(Boolean).join(' · '))
    }
  }
  if (Array.isArray(m.buttons))
    for (const item of m.buttons) {
      const button = data(item)
      add(
        ['Кнопка', 'Button'][lang],
        [
          str(button.text),
          str(button.command) || (button.url ? ['Ссылка ↗', 'Link ↗'][lang] : ''),
        ]
          .filter(Boolean)
          .join(' → '),
      )
    }
  const operand = m.value === null ? 'null' : str(m.value)
  const change =
    typeof m.value === 'number' && m.value < 0 ? '− ' + Math.abs(m.value) : '+ ' + operand
  const update =
    operand && str(m.ref) && (type === 'set_value' || type === 'add_value')
      ? str(m.ref) + ' ' + (type === 'set_value' ? '→ ' + operand : change)
      : ''
  const hint = commandEntry
    ? ''
    : price ||
      str(m.text) ||
      str(m.command) ||
      str(m.saveAs) ||
      update ||
      routes[0]?.condition ||
      (Array.isArray(m.fileIds) && m.fileIds.length
        ? ['Вложения', 'Attachments'][lang] + ' · ' + m.fileIds.length
        : '') ||
      (type === 'set' && details.length
        ? details.map((d) => d.name).join(', ')
        : details[0]?.value) ||
      ''
  const attachments = type === 'send_message' ? attachmentCount(m.fileIds, m.media) : undefined
  return {
    id,
    type,
    kind,
    kindLabel,
    title,
    entry,
    hint,
    details,
    routes,
    invalid,
    ...(attachments ? { attachments } : {}),
  }
}

export function paymentEntries(workflowId: string, graph?: Map<string, Step> | null) {
  if (!graph) return []
  const steps = [...graph.values()]
  function reachesInvoice(entry: Step) {
    const seen = new Set<string>()
    const pending = [entry]
    while (pending.length) {
      const current = pending.pop()!
      if (seen.has(current.id) || current.invalid) continue
      seen.add(current.id)
      if (current.type === 'create_invoice') return true
      for (const route of current.routes) {
        const next = graph?.get(route.target)
        if (next) pending.push(next)
      }
    }
    return false
  }
  return steps
    .filter(step => step.entry && reachesInvoice(step))
    .map(step => ({ workflowId, entryBlockId: step.id, title: step.entry }))
}

export function readGraph(blocks: WorkflowBlockDto[], locale: Locale) {
  const steps = new Map<string, Step>()
  for (const block of blocks) {
    if (
      typeof block?.id !== 'string' ||
      !block.id ||
      typeof block.type !== 'string' ||
      !block.type ||
      steps.has(block.id)
    )
      return null
    steps.set(block.id, readStep(block, locale))
  }
  for (const step of steps.values()) {
    if (step.routes.some((r) => !steps.has(r.target))) step.invalid = true
  }
  return steps
}
