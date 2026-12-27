import {
  canCheckPresence,
  isLength,
  isMethod,
  isNumber,
  isRef,
  presence,
  type Op,
  type Rule,
} from './condition.ts'
import type { Variable } from './variables'

type Kind = Variable['kind']
export type ValueKind = 'number' | 'string' | 'bool' | 'ref' | 'null'

export function valueKind(value: Rule['value']): ValueKind {
  if (isRef(value)) return 'ref'
  if (typeof value === 'boolean') return 'bool'
  if (value === null) return 'null'
  return typeof value === 'number' ? 'number' : 'string'
}

export function initialValue(type: ValueKind): Rule['value'] {
  switch (type) {
    case 'ref':
      return { ref: '' }
    case 'null':
      return null
    case 'bool':
      return true
    case 'number':
      return Number.NaN
    case 'string':
      return ''
  }
}

function comparable(kind: Kind, op: Op): Kind {
  if (isNumber(op)) return 'number'
  if (isMethod(op)) return 'string'
  return kind
}

export function valueTypes(kind: Kind, op: Op): ValueKind[] {
  if (presence(op)) return []
  if (isNumber(op)) return ['number', 'ref']
  if (isMethod(op)) return ['string', 'ref']
  if (kind === 'object' || kind === 'list') return ['ref', 'null']
  if (kind === 'any') return ['string', 'number', 'bool', 'ref', 'null']
  return [kind, 'ref', 'null']
}

const order: Op[] = ['gt', 'ge', 'lt', 'le']
const size: Op[] = ['length.eq', 'length.ne', 'length.gt', 'length.ge', 'length.lt', 'length.le']

// Unknown JSON output has no static schema. Offer the operations of the
// selected literal (or the other variable), never all possible operations.
export function comparisonFields(rule: Rule, variables: Variable[]) {
  const { ref, op, value } = rule
  const source = variables.find((v) => v.rawReference === ref)
  const kind = source?.kind ?? 'any'
  const type = valueKind(value)
  const otherKind = isRef(value) ? variables.find((v) => v.rawReference === value.ref)?.kind : type
  const target = comparable(kind, op)
  const inferred = target === 'any' ? otherKind : target
  const ops: Op[] = ['eq', 'ne']
  if (isLength(op)) {
    ops.unshift(...size)
  } else if (inferred === 'number') {
    ops.push(...order)
  } else if (inferred === 'string') {
    ops.push('contains', 'startsWith', 'endsWith', 'length.eq')
  } else if (inferred === 'object' || inferred === 'list') {
    ops.push('length.eq')
  }
  if (canCheckPresence(ref) && (source?.optional !== false || presence(op)))
    ops.push('present', 'absent')
  const types = valueTypes(kind, op)
  // Keep an existing comparison legible if an upstream declaration changed.
  if (!ops.includes(op)) ops.unshift(op)
  if (!presence(op) && !types.includes(type)) types.unshift(type)
  return { kind, target, ops, types, type }
}

// Keep both the operation and its operand when replacing a missing source,
// switching to an untyped API result, or picking another compatible field.
function accepts(rule: Rule, source: Variable, variables: Variable[]) {
  const { op, value } = rule
  const { kind } = source
  if (presence(op)) return canCheckPresence(source.rawReference!)
  if (kind === 'any') return true
  if (isLength(op)) return kind === 'string' || kind === 'list' || kind === 'object'
  if (isMethod(op) && kind !== 'string') return false
  if (isNumber(op) && kind !== 'number') return false
  if (isRef(value)) {
    const other = variables.find((v) => v.rawReference === value.ref)?.kind
    return !other || other === 'any' || other === kind
  }
  return valueTypes(kind, op).includes(valueKind(value))
}

export function selectSource(rule: Rule, source: Variable, variables: Variable[]): Rule {
  const ref = source.rawReference!
  const kind = source.kind
  if (rule.ref === ref) return rule
  if (accepts(rule, source, variables)) return { ...rule, ref }
  // A list or map is not a scalar. Start with a count that can actually
  // be typed. Comparing entire containers still works via another variable.
  const op = kind === 'list' || kind === 'object' ? 'length.eq' : 'eq'
  return { ref, op, value: initialValue(valueTypes(kind, op)[0]) }
}

export function selectOperator(rule: Rule, op: Op, variables: Variable[]): Rule {
  const { kind, type } = comparisonFields(rule, variables)
  if (presence(op)) return { ...rule, op, value: null }
  const types = valueTypes(kind, op)
  const keep = !presence(rule.op) && types.includes(type) && isLength(rule.op) === isLength(op)
  return { ...rule, op, value: keep ? rule.value : initialValue(types[0]) }
}
