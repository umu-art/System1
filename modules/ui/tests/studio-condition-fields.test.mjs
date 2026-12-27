import assert from 'node:assert/strict'
import test from 'node:test'
import {
  comparisonFields,
  initialValue,
  selectOperator,
  selectSource,
} from '../src/studio/scenarios/cel/conditionFields.ts'
import { blankRule, readRules, writeRules } from '../src/studio/scenarios/cel/condition.ts'
import {
  availableVariables,
  serviceDialogVariables,
} from '../src/studio/scenarios/cel/variables.ts'
import { createBlock as block } from '../src/studio/scenarios/lifecycle.ts'

const cases = [
  { ref: 'dialog.balance', predicate: 'gt', value: 0, next: 'ok' },
  { ref: 'dialog.generating', predicate: 'eq', value: true, next: 'ok' },
]
const blocks = [
  block('command', 'entry', { scope: 'entry', command: '/video', next: 'init' }),
  block('set', 'init', {
    assign: [
      { op: 'set_if_empty', var: 'dialog.balance', value: 0 },
      { op: 'set_if_empty', var: 'dialog.generating', value: false },
    ],
    next: 'gate',
  }),
  block('condition', 'gate', { cases, default: 'buy' }),
  block('set_value', 'ok', { ref: 'dialog.generating', value: true }),
  block('add_value', 'buy', { ref: 'dialog.balance', value: 1 }),
]
const list = (others = []) =>
  availableVariables(
    blocks,
    'gate',
    'en',
    'predicate',
    undefined,
    serviceDialogVariables([blocks, ...others]),
  )
const variables = list()
const get = (name) => variables.find((v) => v.rawReference === name)
const fields = (rule) => comparisonFields(rule, variables)

test('set_if_empty keeps typed numeric and yes/no operations for existing and newly created branches', () => {
  const [balance, flag] = cases.map((item) => readRules(item, variables).rows[0])
  for (const row of [balance, selectSource(blankRule(), get(balance.ref), variables)]) {
    const { ops, kind, type } = fields(row)
    assert.equal(kind, 'number')
    assert.equal(type, 'number')
    assert.deepEqual(ops, ['eq', 'ne', 'gt', 'ge', 'lt', 'le'])
  }
  for (const row of [flag, selectSource(blankRule(), get(flag.ref), variables)]) {
    const { ops, kind, type } = fields(row)
    assert.equal(kind, 'bool')
    assert.equal(type, 'bool')
    assert.deepEqual(ops, ['eq', 'ne'])
  }
  assert.deepEqual(selectOperator(balance, 'lt', variables), { ...balance, op: 'lt' })
  assert.deepEqual(fields(balance).types, ['number', 'ref'])
  assert.deepEqual(fields(flag).types, ['bool', 'ref', 'null'])
  assert.deepEqual(fields(selectSource(balance, get('event.text'), variables)).ops, [
    'eq',
    'ne',
    'contains',
    'startsWith',
    'endsWith',
    'length.eq',
  ])
})

test('An existing dialog value of another type wins over set_if_empty. Only the chosen operand hints at its type', () => {
  const vars = list([[block('set_value', 'other', { ref: 'dialog.balance', value: 'unknown' })]])
  const source = vars.find((v) => v.rawReference === 'dialog.balance')
  assert.equal(source.kind, 'any')
  assert.equal(source.optional, false)
  for (const [value, expected, excluded] of [
    [0, 'gt', 'contains'],
    ['0', 'contains', 'gt'],
    [false, 'eq', 'contains'],
  ]) {
    const row = { op: 'eq', ref: source.rawReference, value }
    const { ops, types } = comparisonFields(row, vars)
    assert.ok(ops.includes(expected))
    assert.ok(!ops.includes(excluded))
    assert.deepEqual(types, ['string', 'number', 'bool', 'ref', 'null'])
  }
})

test('Collections default to a typed count. Direct object comparisons still accept a variable or null', () => {
  for (const kind of ['list', 'object']) {
    const variable = { kind, path: 'state.data', rawReference: 'state.data' }
    const vars = [variable]
    const row = selectSource(blankRule(), variable, vars)
    assert.equal(row.op, 'length.eq')
    assert.equal(comparisonFields(row, vars).type, 'number')
    const branch = writeRules(cases[0], { join: '&&', rows: [{ ...row, value: 3 }] }, vars)
    assert.deepEqual(JSON.parse(JSON.stringify(branch)), {
      expr: 'size(state.data) == 3',
      next: 'ok',
    })
    const direct = selectOperator(row, 'eq', vars)
    assert.deepEqual(comparisonFields(direct, vars).types, ['ref', 'null'])
    assert.deepEqual(direct.value, initialValue('ref'))
  }
})

test('Changing the operand or the method never silently treats a literal as another type', () => {
  const numeric = { ...blankRule(), ref: 'dialog.balance', op: 'gt', value: 58 }
  const text = selectSource(numeric, get('event.text'), variables)
  assert.equal(text.value, '')
  const length = selectOperator({ ...text, value: 'hello' }, 'length.gt', variables)
  assert.ok(Number.isNaN(length.value))
  assert.equal(selectOperator({ ...length, value: 77 }, 'length.le', variables).value, 77)
  assert.equal(selectOperator({ ...length, value: 77 }, 'eq', variables).value, '')
})

test('Replacing an unavailable variable preserves matching numbers, text, operators and paths', () => {
  const missing = 'dialog.replaced'
  const unknownResult = { rawReference: 'order.result.body', kind: 'any' }
  for (const [op, value, target] of [
    ['gt', 7, 'dialog.balance'],
    ['eq', false, 'dialog.generating'],
    ['startsWith', 'RU-', 'event.text'],
    ['endsWith', '@host', 'event.text'],
    ['contains', 'test', 'event.text'],
    ['length.ge', 3, 'event.text'],
    ['ne', { ref: 'event.text' }, 'event.text'],
  ]) {
    const original = { op, ref: missing, value }
    const moved = selectSource(original, get(target), variables)
    assert.deepEqual(moved, { ...original, ref: target })
    assert.deepEqual(selectSource(moved, unknownResult, variables), {
      ...original,
      ref: unknownResult.rawReference,
    })
    assert.ok(fields(moved).ops.includes(op))
  }
  const text = { ref: missing, op: 'contains', value: '10' }
  const numeric = selectSource(text, get('dialog.balance'), variables)
  assert.equal(numeric.op, 'eq')
  assert.ok(Number.isNaN(numeric.value))
  const contains = selectSource(text, get('event.text'), variables)
  for (const op of ['startsWith', 'endsWith', 'eq', 'ne']) {
    assert.deepEqual(selectOperator(contains, op, variables), { ...contains, op })
  }
})
