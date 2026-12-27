import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  assignmentOps,
  assignmentError,
  changeOperation,
  needsValue,
} from '../src/studio/scenarios/assignment.ts'
import { inspectExpressions } from '../src/studio/scenarios/cel/inspect.ts'

const row = (op, fields = {}) => ({ var: 'state.cart', op, ...fields })
const valid = (item) => assert.equal(assignmentError(item, 'en'), '')
const invalid = (item) => {
  const ru = assignmentError(item, 'ru')
  const en = assignmentError(item, 'en')
  assert.match(ru, /[а-я]/i)
  assert.match(en, /[a-z]/i)
}

test('every operation and its required fields agree with the set schema', () => {
  const yaml = readFileSync(
    new URL('../../../api/src/workflow-blocks.schema.yaml', import.meta.url),
    'utf8',
  )
  const match = yaml.match(
    /^          - type: set\n[\s\S]*?^            schema: \|-\n(              \{[\s\S]*?^              \})/m,
  )
  const schema = JSON.parse(match[1]).properties.assign.items
  assert.deepEqual([...assignmentOps].sort(), schema.properties.op.enum.sort())
  for (const op of assignmentOps) {
    const required = schema.allOf
      .filter((rule) => rule.if.properties.op.enum.includes(op))
      .flatMap((rule) => rule.then.required)
    assert.equal(needsValue(op), required.includes('value'), op)
    const item = row(op)
    for (const key of required)
      item[key] = {
        value: 'input.item',
        key: 'sku',
        match: 'it.sku == input.sku',
        update: 'it.qty + 1',
      }[key]
    valid(item)
    for (const key of required) {
      invalid({ ...item, [key]: undefined })
      invalid({ ...item, [key]: '   ' })
    }
  }
})

test('a cart with item formulas and an optional update round-trips through graph metadata', () => {
  const insert = row('upsert_by', { key: 'sku', value: "{'sku':'abc','qty':2}" })
  const assign = [
    insert,
    { ...insert, update: "{'sku': it.sku, 'qty': it.qty + value.qty}" },
    row('update_where', { match: 'it.qty > 10', update: "{'sku':it.sku,'qty':10}" }),
    row('remove_where', { match: 'it.qty <= value', value: 0 }),
    row('append', { value: 'input.newItem', max_items: 10 }),
  ]
  const block = { id: 'change', type: 'set', metadata: JSON.stringify({ assign }) }
  const read = JSON.parse(block.metadata).assign
  read.forEach(valid)
  assert.deepEqual(
    inspectExpressions([block], 'en').filter((issue) => issue.severity === 'error'),
    [],
  )
  const result = read.map((item) => changeOperation(item, item.op))
  assert.equal(JSON.stringify({ assign: result }), block.metadata)
  assert.deepEqual(result, assign)
  result.forEach((item, index) => assert.equal(item, read[index]))
})

test('switching operations retains compatible fields and removes irrelevant constraints', () => {
  const guarded = Object.freeze(
    row('increment', { value: 0, when: 'input.enabled', min: 0, max: 'state.limit' }),
  )
  assert.deepEqual(changeOperation(guarded, 'decrement'), { ...guarded, op: 'decrement' })
  const text = row('set', { value: '"hello"' })
  assert.equal(changeOperation(text, 'increment').value, 1)
  assert.equal(changeOperation(text, 'merge').value, '')
  assert.equal(
    changeOperation(row('set', { value: 'input.amount' }), 'increment').value,
    'input.amount',
  )
  const append = changeOperation(guarded, 'append')
  assert.deepEqual(append, row('append', { value: 0, when: 'input.enabled' }))
  const prepend = changeOperation({ ...append, max_items: 10 }, 'prepend')
  assert.deepEqual(prepend, { ...append, op: 'prepend', max_items: 10 })
  assert.deepEqual(changeOperation(prepend, 'clear'), row('clear', { when: 'input.enabled' }))
  const remove = row('remove_where', { match: 'it.id == value', value: 'input.id' })
  const edit = changeOperation(remove, 'update_where')
  assert.deepEqual(edit, { ...remove, op: 'update_where' })
  invalid(edit)
  assert.deepEqual(changeOperation({ ...edit, update: 'it' }, 'remove_where'), remove)
  assert.deepEqual(changeOperation({ ...edit, update: 'it' }, 'toggle'), row('toggle'))
  for (const value of [false, 0, null, '""']) {
    assert.deepEqual(
      changeOperation(row('set', { value }), 'set_if_empty'),
      row('set_if_empty', { value }),
    )
    valid(row('set', { value }))
  }
})

test('bounds accept finite numbers, zero and dynamic formulas. The list limit is a positive integer', () => {
  valid(row('increment', { value: 'state.qty', min: 0, max: 'dialog.limit - state.offset' }))
  valid(row('decrement', { value: -0.25, min: 0, max: 0 }))
  invalid(row('increment', { value: 1, min: 1, max: 0 }))
  for (const bad of [Infinity, NaN, ' ', '', false, null]) {
    invalid(row('increment', { value: bad }))
    invalid(row('decrement', { value: 0, min: bad }))
    invalid(row('decrement', { value: 0, max: bad }))
  }
  for (const op of ['append', 'prepend']) {
    valid(row(op, { value: false, max_items: 1 }))
    valid(row(op, { value: null, max_items: undefined }))
    for (const limit of [
      Infinity,
      NaN,
      Number.MAX_SAFE_INTEGER + 1,
      -1,
      0,
      1.5,
      '2',
      'state.limit',
      false,
      null,
    ])
      invalid(row(op, { value: 0, max_items: limit }))
  }
})

test('incomplete changes fail before serialization without guessing variable or expression types', () => {
  valid(row('set', { var: 'input.message.text', value: '""' }))
  valid(row('set', { var: 'dialog.cart', value: null, when: 'false' }))
  valid(row('upsert_by', { key: 'product-id', value: 'input.item' }))
  valid(row('upsert_by', { key: 'sku', value: '{"sku":0}' }))
  invalid(row('upsert_by', { key: 'sku', value: '{"name":"tea"}' }))
  valid(row('merge', { value: "{'sku':input.sku}" }))
  valid(row('merge', { value: '{"sku":1}' }))
  invalid(row('merge', { value: '"text"' }))
  invalid(row('increment', { value: '"text"' }))
  invalid(row('unknown'))
  for (const name of [
    'state.',
    'state.1',
    'input.bad-name',
    'event.text',
    'steps.save.result',
    'dialog.город',
  ])
    invalid(row('clear', { var: name }))
  for (const value of [{}, [], NaN, Infinity]) invalid(row('set', { value }))
  for (const value of [false, null, 1]) {
    invalid(row('upsert_by', { key: 'sku', value }))
    invalid(row('merge', { value }))
  }
  invalid(row('upsert_by', { key: 'sku', value: 'input.item', update: '' }))
  invalid(row('remove_where', { match: true }))
  invalid(row('update_where', { match: 'true', update: 1 }))
  invalid(row('toggle', { when: ' ' }))
})
