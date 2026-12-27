import type { Locale } from '@/studio/locale'
import type { Meta } from '../lifecycle'
import type { Variable } from './variables'
import { celPath, predicateProblem } from './syntax.ts'

type Binding = Pick<Variable, 'path' | 'rawReference'>

const comparison = { eq: '==', ne: '!=', gt: '>', lt: '<', ge: '>=', le: '<=' } as const
const methods = ['contains', 'startsWith', 'endsWith'] as const
export type Op =
  | 'present'
  | 'absent'
  | keyof typeof comparison
  | `length.${keyof typeof comparison}`
  | (typeof methods)[number]
export type Scalar = string | boolean | number | null
export type Rule = {
  ref: string
  op: Op
  value: Scalar | { ref: string }
}
export type Rules = { join: '&&' | '||'; rows: Rule[] }
export const blankRule = (): Rule => ({ ref: '', op: 'eq', value: '' })

export const isLength = (op: Op) => op.startsWith('length.')
export const isMethod = (op: Op) => methods.some((name) => op === name)
export const presence = (op: Op) => op === 'present' || op === 'absent'
export function canCheckPresence(ref: string) {
  return (
    /^(input|state|dialog)\.[a-zA-Z][a-zA-Z0-9_]*$/.test(ref) && celPath(ref.split('.')) === ref
  )
}
export const isNumber = (op: Op) => !isMethod(op) && !presence(op) && op !== 'eq' && op !== 'ne'
export const isRef = (value: Rule['value']): value is { ref: string } =>
  value !== null && typeof value === 'object'

// A ref uses blockId.result and dotted indexes. CEL uses steps[blockId].result
// and numeric subscripts. A typed path from the picker always takes priority.
function pathFor(ref: string, variables: Binding[]) {
  const known = variables.find((item) => item.rawReference === ref)
  if (known) return known.path
  if (ref === 'event.text') return ref
  const named = /^(input|dialog|state|args|config|local)\.(.+)$/.exec(ref)
  const result = /^(.+)\.result(?:\.(.+))?$/.exec(ref)
  if (!named && !result) return null
  const root = named ? [named[1]] : ['steps', result![1], 'result']
  let path = celPath(root)
  const suffix = named?.[2] ?? result?.[2]
  if (!suffix) return path
  for (const key of suffix.split('.')) {
    if (/^\d+$/.test(key)) path += '[' + Number(key) + ']'
    else if (/^[A-Za-z][A-Za-z0-9_]*$/.test(key)) path = celPath([path, key])
    else return null
  }
  return path
}

function formulaFor(rule: Rule, variables: Binding[], draft = false) {
  const source = pathFor(rule.ref, variables)
  if (!source) return null
  if (presence(rule.op))
    return canCheckPresence(rule.ref)
      ? (rule.op === 'absent' ? '!' : '') + 'has(' + source + ')'
      : null
  const rhs = isRef(rule.value)
    ? pathFor(rule.value.ref, variables)
    : typeof rule.value === 'number' && !Number.isFinite(rule.value)
      ? null
      : JSON.stringify(rule.value)
  if (!rhs && !draft) return null
  if (isMethod(rule.op)) return source + '.' + rule.op + '(' + (rhs ? rhs + ')' : '')
  const lhs = isLength(rule.op) ? 'size(' + source + ')' : source
  const op = rule.op.split('.').at(-1) as keyof typeof comparison
  return lhs + ' ' + comparison[op] + ' ' + (rhs ?? '')
}

export function asFormula(rules: Rules, variables: Binding[]) {
  const parts = rules.rows.map((rule) => formulaFor(rule, variables))
  return parts.every(Boolean) ? parts.join(' ' + rules.join + ' ') : ''
}

// Decode only expressions that the editor can reproduce verbatim. Other CEL
// expressions stay editable in full, including comments, macros and nesting.
function split(source: string) {
  const parts: string[] = []
  let join: Rules['join'] | undefined
  let start = 0
  let quoted = false
  for (let i = 0; i < source.length; i++) {
    if (quoted && source[i] === '\\') {
      i++
      continue
    }
    if (source[i] === '"') quoted = !quoted
    if (quoted || source[i] !== ' ') continue
    const op = source.slice(i + 1, i + 3)
    if ((op !== '&&' && op !== '||') || source[i + 3] !== ' ') continue
    if (join && join !== op) return null
    join = op
    parts.push(source.slice(start, i))
    start = i + 4
    i += 3
  }
  parts.push(source.slice(start))
  return { join: join ?? '&&', parts }
}

function parseOne(source: string, paths: Map<string, string>): Rule | null {
  function rhs(text: string) {
    const variable = paths.get(text)
    if (variable) return { ref: variable }
    try {
      const value: unknown = JSON.parse(text)
      if (
        value === null ||
        typeof value === 'string' ||
        typeof value === 'boolean' ||
        (typeof value === 'number' && Number.isFinite(value))
      )
        return value
    } catch {
      /* Only JSON scalar literals are editable here. */
    }
  }
  for (const [path, ref] of paths) {
    if ((source.startsWith('has(') || source.startsWith('!has(')) && canCheckPresence(ref)) {
      if (source === 'has(' + path + ')') return { ref, op: 'present', value: null }
      if (source === '!has(' + path + ')') return { ref, op: 'absent', value: null }
    }
    const length = source.startsWith('size(' + path + ') ')
    if (!length && !source.startsWith(path)) continue
    const tail = source.slice(length ? path.length + 6 : path.length)
    if (!length) {
      for (const op of methods) {
        if (!tail.startsWith('.' + op + '(') || !tail.endsWith(')')) continue
        const value = rhs(tail.slice(op.length + 2, -1))
        if (typeof value === 'string' || (value && typeof value === 'object'))
          return { ref, op, value }
      }
    }
    for (const op of Object.keys(comparison) as (keyof typeof comparison)[]) {
      const prefix = ' ' + comparison[op] + ' '
      if (!tail.startsWith(prefix)) continue
      const value = rhs(tail.slice(prefix.length))
      if (value === undefined) continue
      if ((length || isNumber(op)) && typeof value !== 'number' && !isRef(value)) continue
      if (length && typeof value === 'number' && (!Number.isInteger(value) || value < 0)) continue
      return { ref, op: length ? (('length.' + op) as Op) : op, value }
    }
  }
  return null
}

// Keep partially entered comparisons across branch reordering in the form.
// A symbol cannot be serialized into workflow metadata by JSON.stringify.
const editing = Symbol('comparisons')
type BranchValue = Meta & { [editing]?: Rules }

// The wire expression must never contain an unfinished comparison. The
// formula editor still needs all entered operands, including 0, false and null.
export function formulaText(branch: Meta, rules: Rules | null, variables: Binding[]) {
  if (branch.expr || !rules) return String(branch.expr ?? '')
  return rules.rows.map((row) => formulaFor(row, variables, true)).join(' ' + rules.join + ' ')
}

// Keep unfinished rows when the author edits a different term in formula mode.
// The original rows also distinguish a missing number from a missing variable,
// both displayed as an empty right-hand side.
export function writeFormula(
  previous: Meta,
  expr: string,
  original: Rules | null,
  variables: Variable[],
): BranchValue {
  const branch = { expr, next: previous.next }
  if (!original?.rows.some(invalid) || !expr || expr.length > 16384) return branch
  const parsed = split(expr)
  if (!parsed) return branch
  const rows: Rule[] = []
  for (const [index, part] of parsed.parts.entries()) {
    const old = original.rows[index]
    if (old && (formulaFor(old, variables, true) ?? '') === part) {
      rows.push(old)
      continue
    }
    const changed = readRules({ expr: part }, variables)
    if (changed?.rows.length !== 1) return branch
    rows.push(changed.rows[0])
  }
  return rows.some(invalid) ? writeRules(branch, { rows, join: parsed.join }, variables) : branch
}

export function readRules(branch: BranchValue, variables: Binding[]): Rules | null {
  if (branch[editing]) return branch[editing]
  if ('predicate' in branch && !('expr' in branch)) {
    if (
      !['eq', 'lt', 'gt'].includes(String(branch.predicate)) ||
      typeof branch.ref !== 'string' ||
      !Object.hasOwn(branch, 'value')
    )
      return null
    const op = (branch.transform === 'length' ? 'length.' : '') + String(branch.predicate)
    return {
      join: '&&',
      rows: [{ ref: String(branch.ref ?? ''), op: op as Op, value: branch.value as Scalar }],
    }
  }
  const source = String(branch.expr ?? '')
  if (!source) return { join: '&&', rows: [blankRule()] }
  if (source.length > 16384) return null
  const parsed = split(source)
  if (!parsed) return null
  const paths = new Map(
    variables.flatMap((item) =>
      item.rawReference ? [[item.path, item.rawReference] as const] : [],
    ),
  )
  const rows: Rule[] = []
  for (const part of parsed.parts) {
    const rule = parseOne(part, paths)
    if (!rule) return null
    rows.push(rule)
  }
  const rules = { join: parsed.join, rows }
  return asFormula(rules, variables) === source ? rules : null
}

function invalid(r: Rule) {
  return (
    !r.ref ||
    (isRef(r.value) && !r.value.ref) ||
    (typeof r.value === 'number' &&
      (!Number.isFinite(r.value) ||
        (isLength(r.op) && (r.value < 0 || !Number.isInteger(r.value)))))
  )
}

export function writeRules(previous: Meta, rules: Rules, variables: Variable[]): BranchValue {
  const [row] = rules.rows
  const predicate = row.op.split('.').at(-1)
  const containerSize =
    isLength(row.op) &&
    variables.some((v) => v.rawReference === row.ref && (v.kind === 'list' || v.kind === 'object'))
  const legacy =
    !containerSize &&
    'predicate' in previous &&
    rules.rows.length === 1 &&
    ['eq', 'lt', 'gt'].includes(predicate!) &&
    !isRef(row.value)
  if (legacy) {
    const value: Meta = { ...previous, predicate, ref: row.ref, value: row.value }
    if (isLength(row.op)) value.transform = 'length'
    else delete value.transform
    return value
  }
  return {
    expr: rules.rows.some(invalid) ? '' : asFormula(rules, variables),
    next: previous.next,
    [editing]: rules,
  }
}

export function conditionProblem(branch: BranchValue, locale: Locale) {
  if (!('expr' in branch)) return
  const ru = locale === 'ru'
  if (branch[editing]?.rows.some((row) => isMethod(row.op) && row.value === ''))
    return ru ? 'Укажите текст для поиска.' : 'Enter the text to look for.'
  if (branch[editing] && !branch.expr)
    return ru
      ? 'Выберите переменные и заполните каждое сравнение.'
      : 'Choose the variables and complete each comparison.'
  const source = String(branch.expr ?? '')
  if (!source.trim())
    return ru ? 'Заполните условие перехода.' : 'Enter a condition for this branch.'
  return predicateProblem(source, locale)
}
