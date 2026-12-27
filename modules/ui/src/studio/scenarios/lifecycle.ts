import { routingIssues } from './routing.ts'
import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { object, readJSON } from './blocks/shared.ts'
import { largeBlocks, questionEnd } from './blocks/model.ts'
import { readGraph } from './workflow.ts'
import type { Locale } from '../locale'

export type GraphData = Block[]
export type Draft = {
  base: GraphData | null
  blocks: GraphData
  past: GraphData[]
  future: GraphData[]
}
export type Surface = {
  id: string
  title: string
  live: GraphData | null
  draft?: Draft
  unavailable: boolean
  unfinished?: boolean
}
export type Path = (string | number)[]
export type Port = {
  source: string
  path: Path
  target: string
  label: string
  endOfQuestion?: string
}
export type Issue = {
  workflowId: string
  blockId: string
  message: string
  severity: 'warning' | 'error'
}
export type Meta = Record<string, unknown>

export function metadata(b: Block): Meta {
  try {
    const m: unknown = JSON.parse(b.metadata)
    if (m && typeof m === 'object' && !Array.isArray(m)) return m as Meta
  } catch {
    /* Keep damaged records visible and ineligible for publication. */
  }
  return {}
}
function sorted(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sorted)
  if (value !== null && typeof value === 'object')
    return Object.fromEntries(
      Object.entries(value)
        .sort(([a], [b]) => (a === b ? 0 : a < b ? -1 : 1))
        .map(([k, v]) => [k, sorted(v)]),
    )
  return value
}
export function keyOf(b: Block) {
  const data = readJSON(b.metadata)
  return data === undefined
    ? JSON.stringify([b.id, b.type, 'raw', b.metadata])
    : JSON.stringify([b.id, b.type, sorted(data)])
}
export function same(a: GraphData | null, b: GraphData | null) {
  if (a === b) return true
  if (!a || !b || a.length !== b.length) return false
  const keys = a.map(keyOf).sort()
  return b
    .map(keyOf)
    .sort()
    .every((x, i) => x === keys[i])
}
export function changes(before: GraphData | null, after: GraphData) {
  const old = new Map(before?.map((b) => [b.id, b]))
  const latest = new Map(after.map((b) => [b.id, b]))
  return [...new Set([...latest.keys(), ...old.keys()])].flatMap((id) => {
    const prev = old.get(id),
      next = latest.get(id)
    if (prev && next && keyOf(prev) === keyOf(next)) return []
    const a = prev ? metadata(prev) : {},
      b = next ? metadata(next) : {}
    const fields = [...new Set([...Object.keys(a), ...Object.keys(b)])].filter(
      (k) => JSON.stringify(sorted(a[k])) !== JSON.stringify(sorted(b[k])),
    )
    return [{ id, prev, next, fields }]
  })
}
// The server may already have committed the draft even if a previous tab
// closed before receiving confirmation. Never delete storage based on a cache hit.
export function editableDraft(draft: Draft | undefined, live: GraphData | null) {
  // Retain undo history while editing this revision. Once a new revision
  // arrives, a reverted local edit must not shadow it or require a merge.
  if (!draft || !live || same(draft.base, live)) return draft
  if (same(draft.blocks, live) || same(draft.blocks, draft.base)) return undefined
  return draft
}
export function edit(d: Draft | undefined, base: GraphData | null, blocks: GraphData): Draft {
  return {
    base: d ? d.base : base,
    blocks,
    past: d ? [...d.past.slice(-39), d.blocks] : base ? [base] : [],
    future: [],
  }
}
export function history(d: Draft, redo = false): Draft {
  const src = redo ? d.future : d.past
  if (!src.length) return d
  const last = src.at(-1)!
  return {
    ...d,
    blocks: last,
    past: redo ? [...d.past, d.blocks] : src.slice(0, -1),
    future: redo ? src.slice(0, -1) : [...d.future, d.blocks],
  }
}
// Compare the action the author edited. Merging a colleague's new limit
// with my old hint would produce a question that contradicts itself.
export function comparisonUnits(base: GraphData, local: GraphData, live: GraphData) {
  const original = largeBlocks(base)
  const alternatives = [largeBlocks(local), largeBlocks(live)]
  const existing = new Set(base.map((b) => b.id))
  const owner = new Map<string, string>()
  for (const group of original.values()) {
    for (const id of group.ids) owner.set(id, group.id)
    for (const view of alternatives) {
      for (const id of view.get(group.id)?.ids ?? []) if (!existing.has(id)) owner.set(id, group.id)
    }
  }
  type Unit = { base: GraphData; mine: GraphData; live: GraphData }
  const units = new Map<string, Unit>()
  function collect(graph: GraphData, side: keyof Unit) {
    for (const b of graph) {
      const id = owner.get(b.id) ?? b.id
      let unit = units.get(id)
      if (!unit) {
        unit = { base: [], mine: [], live: [] }
        units.set(id, unit)
      }
      unit[side].push(b)
    }
  }
  collect(base, 'base')
  collect(local, 'mine')
  collect(live, 'live')
  return units
}

export function rebase(
  base: GraphData,
  local: GraphData,
  live: GraphData,
  resolutions: Map<string, 'mine' | 'live'> = new Map(),
  units = comparisonUnits(base, local, live),
) {
  const result = new Map(live.map((b) => [b.id, b]))
  const conflicts: string[] = []
  for (const [id, u] of units) {
    if (same(u.mine, u.base) || same(u.mine, u.live)) continue
    if (!same(u.base, u.live)) {
      const choice = resolutions.get(id)
      if (!choice) {
        conflicts.push(id)
        continue
      }
      if (choice === 'live') continue
    }
    const kept = new Set(u.mine.map((b) => b.id))
    for (const b of u.live) if (!kept.has(b.id)) result.delete(b.id)
    for (const b of u.mine) result.set(b.id, b)
  }
  return { conflicts, blocks: [...result.values()] }
}

export function createBlock(type: string, id: string, m: Meta): Block {
  return { type, id, metadata: JSON.stringify(m) }
}
export function newId(type: string) {
  return type + '_' + crypto.randomUUID().replaceAll('-', '').slice(0, 12)
}
export const commandPattern = /^\/[a-z0-9_]{1,32}$/
export const savePattern = /^[A-Za-z][A-Za-z0-9_]{0,63}$/
const labels: Record<string, [string, string]> = {
  next: ['Далее', 'Next'],
  default: ['Иначе', 'Otherwise'],
  onError: ['Ошибка', 'Error'],
  onSucceeded: ['Оплачено', 'Paid'],
  onCanceled: ['Отмена', 'Canceled'],
  success: ['Успешно', 'Success'],
  error: ['Ошибка', 'Error'],
  timeout: ['Тайм-аут', 'Timeout'],
  conflict: ['Конфликт', 'Conflict'],
  invalid: ['Неверное значение', 'Invalid value'],
}
const paths = new Map<string, string[]>([
  ['condition', ['default']],
  ['create_invoice', ['next', 'onError']],
  ['wait_payment', ['onSucceeded', 'onCanceled']],
  ['handoff_support', ['next', 'onError']],
  ['set', ['next', 'conflict', 'invalid']],
])
export type ComponentPorts = ReadonlyMap<string, readonly string[]>

function portNames(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.filter(
    (key): key is string => typeof key === 'string' && !!key && !key.includes('/'),
  )
}

// The service lists definitions as JSON strings. Keep only the declared exits
// of each version, never a second copy of the component's internal graph.
export function indexComponentPorts(definitions: string[] = []): ComponentPorts {
  const result = new Map<string, string[]>()
  for (const source of definitions) {
    try {
      const { name, version, ports } = object(JSON.parse(source))
      if (
        typeof name === 'string' &&
        name &&
        typeof version === 'number' &&
        Number.isSafeInteger(version) &&
        version > 0
      )
        result.set(name + '@' + version, portNames(ports))
    } catch {
      // A broken entry must not hide the other components in the service.
    }
  }
  return result
}

export function ports(
  b: Block,
  locale: Locale,
  includeEmpty = false,
  catalog?: ComponentPorts,
): Port[] {
  const m = metadata(b),
    out: Port[] = []
  const index = locale === 'ru' ? 0 : 1
  function add(path: Path, value: unknown, label: string) {
    if (includeEmpty || (typeof value === 'string' && value))
      out.push({ path, source: b.id, target: typeof value === 'string' ? value : '', label })
  }
  if (Array.isArray(m.cases))
    m.cases.forEach((c, i) =>
      add(['cases', i, 'next'], c?.next, (index ? 'Branch ' : 'Ветка ') + (i + 1)),
    )
  const component =
    b.type === 'component' || Object.hasOwn(m, 'definition') || Object.hasOwn(m, 'version')
  if (component || b.type === 'http' || b.type === 'poll_http') {
    const on = object(m.on)
    let keys = component ? Object.keys(on) : ['success', 'error', 'timeout']
    if (component && includeEmpty) {
      // An unconnected output ends this branch. It is still part of the
      // component's interface, even after its last link has been removed.
      const declared =
        m.definition !== undefined
          ? portNames(object(m.definition).ports)
          : typeof m.version === 'number' && catalog?.get(b.type + '@' + m.version)
      if (declared) keys = [...new Set([...declared, ...keys])]
    }
    for (const k of keys)
      add(['on', k], Object.hasOwn(on, k) ? on[k] : undefined, component ? k : labels[k][index])
  } else for (const k of paths.get(b.type) ?? ['next']) add([k], m[k], labels[k][index])
  return out
}
export function redirect(blocks: GraphData, port: Port, to: string): GraphData {
  // Only the verified large question exposes a replaceable terminal port.
  // Revalidate against the current graph before consuming that internal step.
  if (port.endOfQuestion) {
    if (!to) return blocks
    const terminal = questionEnd(port.endOfQuestion).id
    const link = largeBlocks(blocks).get(port.endOfQuestion)?.next
    if (
      !link ||
      link.endOfQuestion !== port.endOfQuestion ||
      link.source !== port.source ||
      link.path.length !== port.path.length ||
      link.path[0] !== port.path[0] ||
      to === terminal
    )
      throw Error('Question exit changed')
    blocks = blocks.filter((b) => b.id !== terminal)
  }
  return blocks.map((b) => {
    if (b.id !== port.source) return b
    if (readJSON(b.metadata) === undefined)
      throw Error('Source metadata cannot be rewritten safely')
    const m = metadata(b)
    let node: Meta = m
    for (const part of port.path.slice(0, -1)) {
      if (!Object.hasOwn(node, part))
        Object.defineProperty(node, part, { value: {}, enumerable: true })
      node = node[part] as Meta
    }
    const k = port.path.at(-1)!
    if (to)
      Object.defineProperty(node, k, {
        value: to,
        enumerable: true,
        configurable: true,
        writable: true,
      })
    else delete node[k]
    if (
      port.path[0] === 'on' &&
      ['http', 'poll_http'].includes(b.type) &&
      !Object.keys(m.on as Meta).length
    )
      delete m.on
    return createBlock(b.type, b.id, m)
  })
}
export function replaceBlocks(old: GraphData, remove: string[], add: GraphData, from?: Port) {
  const result = old.filter((b) => !remove.includes(b.id))
  const ids = new Set(result.map((b) => b.id))
  if (add.some((b) => ids.has(b.id)) || new Set(add.map((b) => b.id)).size !== add.length)
    throw Error('Duplicate block id')
  const updated = [...result, ...add]
  return from ? redirect(updated, from, add[0].id) : updated
}
export function removeGroup(blocks: GraphData, remove: string[], to: string, locale: Locale) {
  const keep = blocks.filter((b) => !remove.includes(b.id))
  const incoming = keep.flatMap((b) => ports(b, locale)).filter((p) => remove.includes(p.target))
  return incoming.reduce((acc, p) => redirect(acc, p, to), keep)
}
export function affected(rows: Surface[], selected: Set<string>) {
  return rows.flatMap((r) => {
    const value = selected.has(r.id) && r.draft ? r.draft.blocks : r.live
    return value ? [{ id: r.id, blocks: value }] : []
  })
}

export function inspectPlan(rows: Surface[], selected: Set<string>, locale: Locale) {
  const t = (ru: string, en: string) => (locale === 'ru' ? ru : en)
  const issues: Issue[] = []
  const entries = new Map<string, { id: string; block: string }>()
  const commandWaits = new Set<string>()
  const buttons: { id: string; block: string; command: string; localReply: boolean }[] = []
  const previous = new Set<string>()
  for (const row of rows) {
    for (const b of row.live ?? []) {
      const m = metadata(b)
      if (b.type === 'command' && m.scope === 'entry') previous.add(String(m.command))
    }
    if (selected.has(row.id) && row.unfinished)
      issues.push({
        workflowId: row.id,
        blockId: '',
        severity: 'error',
        message: t('Сначала закончите правку блока', 'Finish editing the block first'),
      })
    if (selected.has(row.id) && row.unavailable)
      issues.push({
        workflowId: row.id,
        blockId: '',
        severity: 'error',
        message: t('Нет актуального графа', 'Current graph unavailable'),
      })
    if (selected.has(row.id) && row.draft && !same(row.live, row.draft.base))
      issues.push({
        workflowId: row.id,
        blockId: '',
        severity: 'error',
        message: t('За время правок сценарий изменился', 'Workflow changed since editing began'),
      })
  }
  for (const { id, blocks } of affected(rows, selected)) {
    const steps = readGraph(blocks, locale)
    const report = (blockId: string, message: string, severity: 'warning' | 'error' = 'error') => {
      if (selected.has(id)) issues.push({ workflowId: id, blockId, message, severity })
    }
    if (!steps) {
      report('', t('Нет идентификатора или он повторяется', 'Missing or duplicate step ID'))
      continue
    }
    if (selected.has(id))
      for (const issue of routingIssues(blocks, locale))
        report(issue.blockId, issue.message, issue.severity)
    const roots: string[] = []
    const groups = largeBlocks(blocks, locale)
    for (const b of blocks) {
      const m = metadata(b)
      if (b.type === 'wait_message' || b.type === 'command') {
        if (!m.next) report(b.id, t('Выберите следующий шаг', 'Choose a next step'))
        if (b.type === 'command' && !commandPattern.test(String(m.command)))
          report(b.id, t('Проверьте команду', 'Invalid command'))
        if (b.type === 'command' && m.scope === 'run') commandWaits.add(String(m.command))
        if (m.scope === 'entry') {
          const key =
            b.type === 'command' ? String(m.command) : t('Входящее сообщение', 'Incoming message')
          roots.push(b.id)
          const existing = entries.get(key)
          const here = { id, block: b.id }
          if (existing && (selected.has(id) || selected.has(existing.id))) {
            const conflict = selected.has(id) ? here : existing
            issues.push({
              workflowId: conflict.id,
              blockId: conflict.block,
              severity: 'error',
              message:
                key + t(' уже запускает другой сценарий', ' already starts another workflow'),
            })
          }
          entries.set(key, here)
        }
      }
      if (b.type === 'condition' && (!m.default || !Array.isArray(m.cases) || !m.cases.length))
        report(b.id, t('Задайте ветки и переход «Иначе»', 'Set branches and a fallback'))
      if (b.type === 'wait_payment' && (!m.onSucceeded || !m.onCanceled))
        report(b.id, t('Нужны оба исхода платежа', 'Both payment outcomes are required'))
      if (steps.get(b.id)?.invalid)
        report(b.id, t('Повреждены данные или переход', 'Invalid data or missing destination'))
      const choice = groups.get(b.id)?.draft
      if (choice?.kind === 'choice') {
        for (const option of choice.options) {
          // A dedicated command wait takes precedence over entries. Only a local
          // wait_message reply can be intercepted by a matching service command.
          if (choice.waitForCommand && !option.external) continue
          buttons.push({ id, block: b.id, command: option.command, localReply: !option.external })
        }
      } else if (Array.isArray(m.buttons))
        for (const button of m.buttons)
          if (typeof button?.command === 'string')
            buttons.push({ id, block: b.id, command: button.command, localReply: false })
    }
    if (!roots.length) report('', t('Нет точки входа', 'No entry point'))
    const seen = new Set(roots)
    for (const root of seen) for (const edge of steps.get(root)?.routes ?? []) seen.add(edge.target)
    for (const b of blocks)
      if (!seen.has(b.id))
        report(b.id, t('Нет пути от входа', 'Unreachable from any entry'), 'warning')
  }
  // A command can be consumed inside a run. Do not invent service dependencies.
  for (const x of buttons) {
    if (x.localReply) {
      const entry = entries.get(x.command)
      if (entry && (selected.has(x.id) || selected.has(entry.id))) {
        const selecting = selected.has(x.id)
        issues.push({
          workflowId: selecting ? x.id : entry.id,
          blockId: selecting ? x.block : entry.block,
          severity: 'error',
          message:
            x.command +
            (selecting
              ? t(
                  ' запустит сценарий вместо выбора. Измените команду кнопки.',
                  ' starts another workflow instead of selecting an option. Change the button command.',
                )
              : t(
                  ' уже используется в блоке выбора. Укажите другую команду.',
                  ' is used by a choice. Use another command.',
                )),
        })
      }
      if (commandWaits.has(x.command))
        issues.push({
          workflowId: x.id,
          blockId: x.block,
          severity: 'warning',
          message:
            x.command +
            t(
              ' может перехватить активное ожидание команды.',
              ' can be intercepted by an active command wait.',
            ),
        })
    } else if (previous.has(x.command) && !entries.has(x.command))
      issues.push({
        workflowId: x.id,
        blockId: x.block,
        severity: 'warning',
        message: t('У кнопки исчез вход ', 'Button lost its entry ') + x.command,
      })
  }
  return issues
}
