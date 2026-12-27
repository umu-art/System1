import type { WorkflowBlockDto } from 's1-ui-api'
import type { Locale } from '@/studio/locale'
import { saveAsPath, translate, writePath } from '../blocks/shared.ts'
import { readGraph, type Step } from '../workflow.ts'
import { celPath, type ExpressionContext } from './syntax.ts'

type Metadata = Record<string, unknown>
type Kind = 'string' | 'number' | 'bool' | 'object' | 'list' | 'any'
type Field = { keys: string[]; kind: Kind; label: string; optional?: boolean }
type Write = Omit<Field, 'label'> & { unset?: boolean; fallback?: boolean }

export type Variable = {
  group: string
  label: string
  path: string
  rawReference?: string
  sourceId?: string
  sourceKind?: Step['kind'] | Step['badge']
  kind: Kind
  optional: boolean
}

export const object = (value: unknown): Metadata =>
  value && typeof value === 'object' && !Array.isArray(value) ? (value as Metadata) : {}

export const rows = (value: unknown): Metadata[] => (Array.isArray(value) ? value.map(object) : [])

export function metadata(block: WorkflowBlockDto): Metadata {
  try {
    return object(JSON.parse(block.metadata))
  } catch {
    return {}
  }
}

function kindOf(value: unknown, expression = false): Kind {
  if (typeof value === 'boolean') return 'bool'
  if (typeof value === 'number') return 'number'
  if (typeof value === 'string') {
    if (!expression) return 'string'
    const trimmed = value.trim()
    if (/^(['"])(?:\\.|(?!\1)[^\\])*\1$/.test(trimmed)) return 'string'
    if (/^(true|false)$/.test(trimmed)) return 'bool'
    if (/^-?\d+(\.\d+)?$/.test(trimmed)) return 'number'
    if (trimmed.startsWith('[') || trimmed.startsWith('{')) {
      try {
        const selector = '[event.text]'
        const choice = trimmed.endsWith(selector)
        const literal = JSON.parse(choice ? trimmed.slice(0, -selector.length) : trimmed)
        if (!choice) return Array.isArray(literal) ? 'list' : 'object'
        // Choice stores a lookup by command, not the whole object.
        const values = Object.values(object(literal))
        if (values.length && values.every((item) => typeof item === 'string')) return 'string'
      } catch {
        // Other CEL expressions need runtime evaluation.
      }
    }
  }
  return 'any'
}

function assignmentKind(row: Metadata): Kind {
  switch (row.op) {
    case 'toggle':
      return 'bool'
    case 'increment':
    case 'decrement':
      return 'number'
    case 'merge':
      return 'object'
    case 'append':
    case 'prepend':
    case 'update_where':
    case 'remove_where':
    case 'upsert_by':
      return 'list'
    case 'set':
    case 'set_if_empty':
      return kindOf(row.value, true)
    default:
      return 'any'
  }
}

// Strings in set.assign are expressions. Strings in set_value are literals.
export function writes(type: string, m: Metadata, before?: number): Write[] {
  const values: Write[] = []
  function add(path: unknown, kind: Kind, optional = false, op?: unknown) {
    if (typeof path === 'string' && /^(input|state|dialog)\..+/.test(path)) {
      values.push({
        keys: path.split('.'),
        kind,
        optional,
        unset: op === 'unset',
        fallback: op === 'set_if_empty',
      })
    }
  }
  if (type === 'wait_message' && typeof m.saveAs === 'string' && m.saveAs) {
    values.push({ keys: ['input', m.saveAs], kind: 'string' })
  } else if (type === 'set') {
    for (const row of rows(m.assign).slice(0, before)) {
      if (row.when !== 'false') add(row.var, assignmentKind(row), !!row.when, row.op)
    }
  } else if (type === 'add_value' || type === 'set_value') {
    add(m.ref, type === 'add_value' ? 'number' : kindOf(m.value))
  }
  return values
}

// Result keys must come from executor writes, not from arbitrary metadata or API samples.
// undefined means the service component's output contract is not included in this graph.
export function resultFields(type: string, m: Metadata, locale: Locale): Field[] | undefined {
  const fields: Field[] = []
  const add = (key: string, kind: Kind, ru: string, en: string, optional = false) =>
    fields.push({ keys: key.split('.'), kind, label: locale === 'ru' ? ru : en, optional })

  switch (type) {
    case 'command':
    case 'send_message':
    case 'set_value':
    case 'add_value':
    case 'condition':
      break
    case 'wait_message':
      add('text', 'string', 'Текст ответа', 'Reply text')
      add('fileIds', 'list', 'ID вложений', 'Attachment IDs')
      add('files', 'list', 'Вложения', 'Attachments')
      // routing.go maps only these five fields into the message result.
      add('files.0.name', 'string', 'Имя первого файла', 'First file name', true)
      add('files.0.kind', 'string', 'Вид первого файла', 'First file kind', true)
      add('files.0.mimeType', 'string', 'MIME-тип первого файла', 'First file MIME type', true)
      add(
        'files.0.size',
        'number',
        'Размер первого файла в байтах',
        'First file size in bytes',
        true,
      )
      add('files.0.id', 'string', 'ID первого файла', 'First file ID', true)
      break
    case 'create_invoice':
    case 'wait_payment': {
      const invoice = type === 'create_invoice'
      add('paymentId', 'string', 'ID платежа', 'Payment ID')
      add(
        'status',
        'string',
        invoice ? 'Статус при создании' : 'Статус оплаты',
        invoice ? 'Status at creation' : 'Payment status',
      )
      add('amount.value', 'string', 'Сумма', 'Amount', !invoice)
      add('amount.currency', 'string', 'Валюта', 'Currency', !invoice)
      if (invoice) {
        add('paymentUrl', 'string', 'Ссылка на оплату', 'Payment link', true)
        add('description', 'string', 'Назначение платежа', 'Payment description')
        add('refundStatus', 'string', 'Статус возврата', 'Refund status')
      }
      break
    }
    case 'http':
    case 'poll_http': {
      const request = type === 'http' ? m : object(m.request)
      const response = object(request.response)
      add('status', 'number', 'Код ответа', 'Status code', true)
      add(
        'body',
        response.type === 'file' ? 'object' : response.type === 'text' ? 'string' : 'any',
        'Тело ответа',
        'Response body',
        true,
      )
      if (response.type === 'file') {
        add('body.id', 'string', 'ID файла', 'File ID', true)
        add('body.kind', 'string', 'Вид файла', 'File kind', true)
        add('body.name', 'string', 'Имя файла', 'File name', true)
        add('body.mimeType', 'string', 'MIME-тип', 'MIME type', true)
        add('body.size', 'number', 'Размер в байтах', 'Size in bytes', true)
      }
      if (rows(response.files).length) add('fileIds', 'list', 'ID вложений', 'Attachment IDs', true)
      if (type === 'poll_http') add('checks', 'number', 'Число проверок', 'Checks')
      add('attempts', 'number', 'Число попыток', 'Attempts', true)
      add('error', 'string', 'Текст ошибки', 'Error message', true)
      break
    }
    case 'set':
      add('changed', 'list', 'Изменённые переменные', 'Changed variables', true)
      add('before', 'object', 'Прежние значения', 'Previous values', true)
      if (m.invalid) add('error', 'string', 'Текст ошибки', 'Error message', true)
      break
    case 'handoff_support':
      add('error', 'string', 'Текст ошибки', 'Error message')
      add('code', 'string', 'Код ошибки', 'Error code')
      break
    default: {
      if (!m.definition) return undefined
      for (const [key, output] of Object.entries(object(object(m.definition).outputs))) {
        const kind = object(output).type
        fields.push({
          keys: [key],
          label: key,
          kind:
            kind === 'string' ||
            kind === 'bool' ||
            kind === 'number' ||
            kind === 'object' ||
            kind === 'list'
              ? kind
              : 'any',
        })
      }
    }
  }
  return fields
}

// Only consider paths that can get here *before* visiting the edited step. A back
// edge must not offer an output that only exists on a second trip through a loop.
function predecessors(graph: Map<string, Step>, target: string) {
  const parents = new Map<string, Set<string>>()
  for (const step of graph.values()) {
    if (step.id === target) continue
    for (const route of step.routes) {
      if (!parents.has(route.target)) parents.set(route.target, new Set())
      parents.get(route.target)!.add(step.id)
    }
  }
  const upstream = new Set([target])
  for (const id of upstream) {
    for (const parent of [...(parents.get(id) ?? [])].sort()) upstream.add(parent)
  }
  const entries = [...upstream].filter((id) => graph.get(id)?.entry)
  const starts = entries.length ? entries : [...upstream].filter((id) => !parents.has(id))
  function reachable(skip?: string) {
    const seen = new Set(starts.filter((id) => id !== skip))
    for (const id of seen) {
      if (id === target) continue
      for (const { target: next } of graph.get(id)?.routes ?? []) {
        if (next !== skip && upstream.has(next)) seen.add(next)
      }
    }
    return seen
  }
  const active = reachable()
  const steps = [...upstream]
    .filter((id) => id !== target && active.has(id))
    .map((id) => ({
      id,
      optional: reachable(id).has(target),
      through: (to: unknown) => to === target || (typeof to === 'string' && upstream.has(to)),
    }))
  return { starts, active, steps }
}

type Binding = { keys: string[]; kind: Kind; optional: boolean }
type Bindings = Map<string, Binding>

// A named answer in a large Question is a copy of wait_message.result.text.
// Use the output contract for this copy, never guess from the variable's name.
function graphWrites(
  block: WorkflowBlockDto,
  source: Map<string, WorkflowBlockDto>,
  before?: Bindings,
  m = metadata(block),
) {
  const values = writes(block.type, m)
  const ref = object(m.value).ref
  if (block.type !== 'set_value' || !values.length || typeof ref !== 'string') return values
  if (ref === 'event.text') values[0].kind = 'string'
  else if (before?.has(ref)) values[0].kind = before.get(ref)!.kind
  else {
    const separator = '.result.'
    const marker = ref.lastIndexOf(separator)
    const owner = marker > 0 && source.get(ref.slice(0, marker))
    if (owner) {
      const results = resultFields(owner.type, metadata(owner), 'en')
      values[0].kind =
        results?.find((field) => field.keys.join('.') === ref.slice(marker + separator.length))
          ?.kind ?? 'any'
    }
  }
  return values
}

function namedVariable(rawReference: string, binding: Binding, locale: Locale): Variable {
  const { keys, kind, optional } = binding
  const t = translate(locale)
  const group =
    keys[0] === 'input'
      ? t('Ответы', 'Answers')
      : keys[0] === 'state'
        ? t('Переменные запуска', 'Run variables')
        : t('Переменные диалога', 'Dialog variables')
  return {
    group,
    label: keys.slice(1).join('.'),
    path: celPath(keys),
    rawReference,
    kind,
    optional,
  }
}

// Collect declared destinations separately from values readable at a specific step.
function collectNames(keys: Bindings, workflow: readonly WorkflowBlockDto[], dialogOnly: boolean) {
  const source = new Map(workflow.map((block) => [block.id, block]))
  for (const block of workflow) {
    if (!['set', 'set_value', 'add_value', 'wait_message'].includes(block.type)) continue
    if (dialogOnly && block.type === 'wait_message') continue
    for (const write of graphWrites(block, source)) {
      if (write.unset || (dialogOnly && write.keys[0] !== 'dialog')) continue
      const name = write.keys.join('.')
      if (!/^(input|state|dialog)\.[A-Za-z]\w*(?:\.(?:[A-Za-z]\w*|\d+))*$/.test(name)) continue
      const old = keys.get(name)
      const kind = old && old.kind !== write.kind ? 'any' : write.kind
      keys.set(name, { keys: write.keys, kind, optional: true })
    }
  }
}

// Only dialog keys can survive a run. A key seen in another workflow
// need not exist for this participant, even if every writer agrees on its type.
export function serviceDialogVariables(
  workflows: readonly (readonly WorkflowBlockDto[])[],
): Bindings {
  const keys: Bindings = new Map()
  for (const workflow of workflows) collectNames(keys, workflow, true)
  return keys
}

// A reply is text. It may reuse a name written later in the same workflow,
// but that does not make the value available earlier in a formula.
export function replyVariables(
  blocks: readonly WorkflowBlockDto[],
  locale: Locale,
  simple: boolean,
  dialog: Bindings = new Map(),
): Variable[] {
  const keys: Bindings = simple ? new Map() : new Map(dialog)
  collectNames(keys, blocks, false)
  const result: Variable[] = []
  const accepted = simple ? saveAsPath : writePath
  for (const [path, binding] of keys) {
    if (binding.kind !== 'string' && binding.kind !== 'any') continue
    if (!accepted.test(path)) continue
    result.push(namedVariable(path, binding, locale))
  }
  return result
}

// Keep a value mandatory only if every path to this point carries it. Once
// merged, a type can only widen to 'any' and a required value can become optional.
function mergeBindings(known: Bindings, incoming: Bindings) {
  let changed = false
  for (const [name, old] of known) {
    const next = incoming.get(name)
    const optional = old.optional || !next || next.optional
    const kind = next && old.kind !== next.kind ? 'any' : old.kind
    if (optional !== old.optional || kind !== old.kind) {
      known.set(name, { ...old, kind, optional })
      changed = true
    }
  }
  for (const [name, value] of incoming) {
    if (known.has(name)) continue
    known.set(name, { ...value, optional: true })
    changed = true
  }
  return changed
}

function afterWrites(before: Bindings, assignments: Write[]) {
  if (!assignments.length) return before
  const result = new Map(before)
  for (const { keys, kind, optional, unset, fallback } of assignments) {
    const name = keys.join('.')
    const prefix = name + '.'
    for (const [key, old] of result) {
      if (!key.startsWith(prefix) && !(unset && key === name)) continue
      if (optional || fallback) result.set(key, { ...old, optional: true })
      else result.delete(key)
    }
    if (unset) continue
    const old = result.get(name)
    result.set(name, {
      keys,
      // set_if_empty guarantees a key on success but keeps a nonempty previous value.
      kind: (optional || fallback) && old && old.kind !== kind ? 'any' : kind,
      optional: !!optional && (!old || old.optional),
    })
  }
  return result
}

// Visit a loop again only when another path changes what can reach it.
// The edited step itself is a boundary, even if it has a back edge.
function bindingsAt(
  graph: Map<string, Step>,
  source: Map<string, WorkflowBlockDto>,
  target: string,
  { starts, active }: ReturnType<typeof predecessors>,
  dialog: Bindings,
) {
  const inputs = new Map(starts.map((id) => [id, new Map(dialog)]))
  const pending = new Set(starts)
  function forward(id: string, values: Bindings) {
    const old = inputs.get(id)
    if (!old) inputs.set(id, new Map(values))
    else if (!mergeBindings(old, values)) return
    pending.add(id)
  }
  for (const id of pending) {
    pending.delete(id)
    if (id === target) continue
    const block = source.get(id)!
    const m = metadata(block)
    const before = inputs.get(id)!
    const after = afterWrites(before, graphWrites(block, source, before, m))
    for (const { target: next } of graph.get(id)!.routes) {
      if (!active.has(next)) continue
      if (next === m.next) forward(next, after)
      // A rejected set leaves the input untouched, even when it shares
      // a destination with the success branch.
      if (next !== m.next || next === m.conflict || next === m.invalid) forward(next, before)
    }
  }
  return inputs.get(target) ?? new Map<string, Binding>()
}

export function availableVariables(
  blocks: WorkflowBlockDto[],
  blockId: string,
  locale: Locale,
  context: ExpressionContext = 'value',
  assignmentIndex?: number,
  dialog: Bindings = new Map(),
): Variable[] {
  const t = translate(locale)
  const variables: Variable[] = []
  const graph = readGraph(blocks, locale)
  const source = new Map(blocks.map((block) => [block.id, block]))
  const current = source.get(blockId)
  if (context === 'poll' || context === 'httpFile') {
    const group = t('Ответ этого запроса', 'Current response')
    variables.push(
      {
        group,
        label: t('Тело ответа', 'Response body'),
        path: 'response.body',
        kind: 'any',
        optional: true,
      },
      {
        group,
        label: t('Код ответа', 'Status code'),
        path: 'response.status',
        kind: 'number',
        optional: false,
      },
    )
  } else if (context === 'listItem' || context === 'listPredicate') {
    const group = t('Обработка списка', 'List operation')
    variables.push({
      group,
      label: t('Текущий элемент', 'Current item'),
      path: 'it',
      kind: 'any',
      optional: false,
    })
    if (
      assignmentIndex === undefined ||
      !current ||
      rows(metadata(current).assign)[assignmentIndex]?.value !== undefined
    )
      variables.push({
        group,
        label: t('Заданное значение', 'Assigned value'),
        path: 'value',
        kind: 'any',
        optional: false,
      })
  }

  function addNames(names: Bindings) {
    for (const [path, binding] of names) variables.push(namedVariable(path, binding, locale))
  }
  const outputs: Variable[] = []
  if (graph && current) {
    const paths = predecessors(graph, blockId)
    let names = bindingsAt(graph, source, blockId, paths, dialog)
    if (current.type === 'set' && assignmentIndex !== undefined) {
      names = afterWrites(names, writes('set', metadata(current), assignmentIndex))
    }
    addNames(names)
    for (const { id, optional, through } of paths.steps) {
      const block = source.get(id)!
      const m = metadata(block)
      const type = block.type
      const success = through(m.next)
      const alternate = through(m.invalid) || through(m.conflict) || through(m.onError)
      if (type === 'create_invoice' && !success) continue
      const fields = resultFields(type, m, locale) ?? []
      for (const field of fields) {
        if (type === 'set' && !(field.keys[0] === 'error' ? through(m.invalid) : success)) continue
        let kind = field.kind
        if (type === 'http' || type === 'poll_http') {
          const on = object(m.on)
          const failed = through(on.error) || through(on.timeout) || through(m.onError)
          if (field.keys[0] === 'error' && !failed) continue
          if ((field.keys[0] === 'fileIds' || field.keys.length > 1) && !through(on.success))
            continue
          if (field.keys[0] === 'body' && field.keys.length === 1 && failed) kind = 'any'
        }
        outputs.push({
          group: graph.get(id)!.title + ' · ' + id,
          label: field.label,
          path:
            type === 'wait_message' && field.keys[0] === 'files' && field.keys[1] === '0'
              ? celPath(['steps', id, 'result', 'files']) + '[0].' + field.keys[2]
              : celPath(['steps', id, 'result', ...field.keys]),
          sourceId: id,
          rawReference: [id, 'result', ...field.keys].join('.'),
          kind,
          optional: optional || !!field.optional || (type === 'create_invoice' && alternate),
        })
      }
    }
  }
  if (!current && graph) {
    // A just-added block may be previewed before joining the current graph.
    addNames(dialog)
  }
  return [
    ...variables,
    ...outputs,
    {
      group: t('Текущее событие', 'Current event'),
      label: t('Текст сообщения', 'Message text'),
      path: 'event.text',
      rawReference: 'event.text',
      kind: 'string',
      optional: false,
    },
  ]
}
