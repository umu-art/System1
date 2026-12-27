import type { Locale } from '../locale'
import { largeBlocks, type LargeKind } from './blocks/model.ts'
import { object, readJSON, translate, type Translate } from './blocks/shared.ts'
import { ports, type GraphData, type Port } from './lifecycle.ts'
import { messageView } from './cel/display.ts'
import { isLength, isRef, readRules, type Rule } from './cel/condition.ts'
import { availableVariables, rows, writes, resultFields } from './cel/variables.ts'
import { celPath } from './cel/syntax.ts'
import { attachmentCount, readGraph, type Step } from './workflow.ts'

export const names: Record<LargeKind, [string, string]> = {
  question: ['Вопрос', 'Question'],
  choice: ['Выбор', 'Choice'],
  checkout: ['Оплата', 'Payment'],
  web: ['Запрос API', 'Web request'],
}
const kinds: Record<LargeKind, Step['kind']> = {
  question: 'message',
  choice: 'condition',
  checkout: 'payment',
  web: 'request',
}
const scopes = new Map<string, [string, string]>([
  ['input', ['Ответы', 'Answers']],
  ['state', ['Переменные запуска', 'Run variables']],
  ['dialog', ['Переменные диалога', 'Dialog variables']],
])
const operators = new Map([
  ['eq', '='],
  ['ne', '≠'],
  ['gt', '>'],
  ['lt', '<'],
  ['ge', '≥'],
  ['le', '≤'],
])

function scalar(value: unknown, t: Translate) {
  if (value === null) return 'null'
  if (typeof value !== 'boolean') return JSON.stringify(value)
  return value ? t('да', 'yes') : t('нет', 'no')
}

// Names on a card are descriptive, never a promise of availability. Only the
// picker needs the full analysis of paths reaching a particular block.
function conditionNames(blocks: GraphData, locale: Locale, t: Translate) {
  const names = new Map<string, { path: string; rawReference: string; label: string }>()
  function add(keys: string[], label: string, rawReference = keys.join('.')) {
    const path = celPath(keys)
    names.set(path, { path, rawReference, label })
  }
  add(['event', 'text'], t('Текст сообщения', 'Message text'))
  for (const block of blocks) {
    const metadata = object(readJSON(block.metadata))
    for (const item of writes(block.type, metadata)) {
      if (!item.unset) add(item.keys, item.keys.slice(1).join('.'))
    }
    for (const field of resultFields(block.type, metadata, locale) ?? []) {
      const keys = [block.id, 'result', ...field.keys]
      add(['steps', ...keys], field.label, keys.join('.'))
    }
  }
  return [...names.values()]
}

// Render a comparison only when we can recover it exactly. The details panel
// still receives the unmodified expression for unsupported formulas.
function conditionSummary(
  block: GraphData[number],
  variables: ReturnType<typeof conditionNames>,
  t: Translate,
) {
  const cases = rows(object(readJSON(block.metadata)).cases)
  if (!cases.length) return
  const rules = cases.map((row) => readRules(row, variables))
  const refs = rules.flatMap(
    (group) => group?.rows.flatMap((r) => (isRef(r.value) ? [r.ref, r.value.ref] : [r.ref])) ?? [],
  )
  // Preserve the source when two different paths in a comparison would
  // display the same name (for example input.code and dialog.code).
  const distinct = new Set(refs)
  const names = new Set(
    [...distinct].map((ref) => variables.find((v) => v.rawReference === ref)?.label ?? ref),
  )
  if (names.size !== distinct.size) return
  const scope = refs[0]?.split('.')[0]
  const label =
    rules.every(Boolean) && scope && refs.every((key) => key.startsWith(scope + '.'))
      ? scopes.get(scope)
      : null
  function name(ref: string) {
    const item = variables.find((v) => v.rawReference === ref)
    if (label) return ref.slice(scope.length + 1)
    if (!item || variables.some((v) => v.label === item.label && v.rawReference !== ref)) return ref
    return item.label
  }
  function show(rule: Rule) {
    if (rule.op === 'present') return name(rule.ref) + t(' задана', ' exists')
    if (rule.op === 'absent') return name(rule.ref) + t(' отсутствует', ' is missing')
    const key = rule.op.split('.').at(-1)!
    const op =
      operators.get(key) ??
      (key === 'contains'
        ? t('содержит', 'contains')
        : key === 'startsWith'
          ? t('начинается с', 'starts with')
          : t('заканчивается на', 'ends with'))
    const lhs = (isLength(rule.op) ? t('Длина ', 'Length of ') : '') + name(rule.ref)
    const rhs = isRef(rule.value) ? name(rule.value.ref) : scalar(rule.value, t)
    return [lhs, op, rhs].join(' ')
  }
  const conditions = rules.map((group) =>
    group?.rows.map(show).join(group.join === '&&' ? t(' и ', ' and ') : t(' или ', ' or ')),
  )
  const binary = cases.length === 1
  return {
    title: t('Условие', 'Condition'),
    kindLabel: binary
      ? label
        ? t(...label)
        : rules[0]
          ? t('Сравнение', 'Comparison')
          : t('Формула', 'Formula')
      : t('Первое совпадение', 'First match'),
    hint: binary
      ? (conditions[0] ?? String(cases[0].expr ?? ''))
      : conditions.map((text, i) => text ?? t('Ветка ', 'Branch ') + (i + 1)).join(' · '),
    conditions,
  }
}

// A scope is useful context on a card. Only shorten references we can
// identify structurally. A literal, an arbitrary formula or a mixed set of
// assignments must never be rewritten as if they shared the same scope.
function summary(step: Step, block: GraphData[number], t: Translate) {
  if (step.invalid || step.kind !== 'data') return {}
  const data = object(readJSON(block.metadata))
  const refs =
    block.type === 'set' && Array.isArray(data.assign)
      ? data.assign.map((row) => object(row).var)
      : [data.ref]
  const first = refs[0]
  if (typeof first !== 'string') return {}
  const scope = first.split('.')[0]
  const label = scopes.get(scope)
  const prefix = scope + '.'
  if (!label || !refs.every((ref) => typeof ref === 'string' && ref.startsWith(prefix))) return {}
  const kindLabel = t(...label)
  const name = first.slice(prefix.length)
  if (block.type === 'set')
    return { kindLabel, hint: refs.map((ref) => String(ref).slice(prefix.length)).join(', ') }
  if (
    block.type === 'set_value' &&
    Object.hasOwn(data, 'value') &&
    (data.value === null || typeof data.value !== 'object')
  )
    return { kindLabel, hint: name + ' → ' + scalar(data.value, t) }
  return step.hint.startsWith(prefix) ? { kindLabel, hint: step.hint.slice(prefix.length) } : {}
}

// The canvas is a projection. Connecting a visible edge edits the original
// source and path, including a non-default entrance or a parallel edge.
export function project(blocks: GraphData, locale: Locale) {
  const raw = readGraph(blocks, locale)
  if (!raw) return null
  const lang = locale === 'ru' ? 0 : 1
  const t = translate(locale)
  const groups = largeBlocks(blocks, locale)
  let variables: ReturnType<typeof conditionNames> | undefined
  const container = new Map<string, string>(),
    entrances = new Map<string, string>()
  const steps = new Map<string, Step>(),
    outgoing = new Map<string, Port[]>()
  const targets = new Map<string, Step>()
  for (const group of groups.values()) {
    for (const id of group.ids) container.set(id, group.id)
    for (const entry of group.entries ?? [])
      if (entry.id !== group.id)
        entrances.set(entry.id, t('Без повтора вопроса', 'Skip the prompt'))
  }
  for (const b of blocks) {
    const id = b.id,
      group = groups.get(id)
    if (!group && container.has(id)) continue
    const original = raw.get(id)!
    const outputs = group ? group.outputs : ports(b, locale)
    const binary =
      !group &&
      b.type === 'condition' &&
      !original.invalid &&
      outputs.length === 2 &&
      outputs[0].path[0] === 'cases' &&
      outputs[1].path[0] === 'default' &&
      original.routes[0]?.condition
    const branch =
      !group && b.type === 'condition' && !original.invalid
        ? conditionSummary(b, (variables ??= conditionNames(blocks, locale, t)), t)
        : undefined
    const links = binary
      ? outputs.map((p, i) => ({ ...p, label: i === 0 ? t('Да', 'Yes') : t('Нет', 'No') }))
      : !branch
        ? outputs
        : outputs.map((p) => {
            const label = p.path[0] === 'cases' && branch.conditions[Number(p.path[1])]
            if (
              !label ||
              label.length > 28 ||
              branch.conditions.indexOf(label) !== branch.conditions.lastIndexOf(label)
            )
              return p
            return { ...p, label }
          })
    outgoing.set(id, links)
    const choice = group?.draft.kind === 'choice' ? group.draft : undefined
    const commands = choice?.options.filter((o) => o.external) ?? []
    const routes = links.map((p) => {
      const via = entrances.get(p.target)
      // An unconnected case may have been skipped by readGraph. Its condition
      // must not shift to another port. Use the case's actual index.
      const condition =
        !group && p.path[0] === 'cases' && !original.invalid
          ? (branch?.conditions[Number(p.path[1])] ?? original.routes[Number(p.path[1])]?.condition)
          : undefined
      const outcome = choice?.waitForCommand || (p.path[0] !== 'next' && p.path[0] !== 'default')
      return {
        label: via ? (outcome || links.length > 1 ? p.label + ' · ' + via : via) : p.label,
        ...(condition ? { condition } : {}),
        target: container.get(p.target) ?? p.target,
        ...(via || (links.length === 1 && outcome) ? { alwaysLabel: true } : {}),
      }
    })
    const step: Step = group
      ? {
          ...original,
          kind: kinds[group.kind],
          badge: group.kind === 'question' || group.kind === 'choice' ? group.kind : undefined,
          kindLabel: commands.length
            ? commands.map((o) => o.text + ' → ' + o.command).join(' · ')
            : {
                question: ['Ответ клиента', 'Customer reply'],
                choice:
                  choice?.mode === 'save'
                    ? ['Сохранить ответ', 'Save the reply']
                    : ['Переход по кнопке', 'Branch by button'],
                checkout: ['Счёт со ссылкой', 'Payment link'],
                web:
                  group.draft.kind === 'web' && group.draft.poll.enabled
                    ? ['С проверкой статуса', 'With a status check']
                    : ['Интеграция', 'Integration'],
              }[group.kind][lang],
          title: names[group.kind][lang],
          hint:
            group.draft.kind === 'checkout'
              ? group.draft.description.trim() || group.draft.text || group.draft.button
              : group.hint,
          ...(group.draft.kind === 'checkout' && {
            attachments: attachmentCount(group.draft.fileIds),
          }),
          routes,
        }
      : branch
        ? {
            ...original,
            title: branch.title,
            kindLabel: branch.kindLabel,
            hint: branch.hint,
            routes,
          }
        : { ...original, ...summary(original, b, t), routes }
    if (step.type === 'send_message' && step.hint.includes('{{')) {
      const source = step.hint
      step.hint = messageView(source, availableVariables(blocks, id, locale), locale).text
      step.details = step.details.map((d) => (d.value === source ? { ...d, value: step.hint } : d))
    }
    steps.set(id, step)
    targets.set(id, step)
    for (const entrance of group?.entries ?? [])
      targets.set(entrance.id, { ...step, id: entrance.id, title: entrance.label })
  }
  return { steps, groups, raw, container, outgoing, targets }
}
