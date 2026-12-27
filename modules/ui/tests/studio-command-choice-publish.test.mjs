import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createBlock, edit, inspectPlan } from '../src/studio/scenarios/lifecycle.ts'
import { largeBlocks } from '../src/studio/scenarios/blocks/model.ts'

const start = (command, next = 'end') =>
  createBlock('command', 'start', { command, scope: 'entry', next })
const end = createBlock('send_message', 'end', { text: 'Thank you' })
const row = (id, live, draft) => ({
  id,
  live,
  draft: draft && edit(undefined, live, draft),
})
const inspect = (rows, id) => inspectPlan(rows, new Set([id]), 'en')
const catalog = [start('/catalog'), end]
const menu = (buttons) =>
  createBlock('send_message', 'menu', { text: 'Your order', buttons, next: 'reply' })
const browse = { command: '/catalog', text: 'Browse' }
const pay = { command: '/pay', text: 'Pay' }
const exact = [
  start('/order', 'menu'),
  menu([browse, pay]),
  createBlock('command', 'reply', { command: pay.command, scope: 'run', next: 'end' }),
  end,
]
const mixed = [
  start('/order', 'menu'),
  menu([pay, browse, { command: '/cancel', text: 'Cancel' }]),
  createBlock('wait_message', 'reply', { resetAfterReceive: true, next: 'route' }),
  createBlock('condition', 'route', {
    cases: ['/pay', '/cancel'].map((value) => ({
      predicate: 'eq',
      ref: 'reply.result.text',
      value,
      next: 'end',
    })),
    default: 'menu',
  }),
  end,
]

test('a dedicated command wait takes priority over an entry without intercepting itself', () => {
  assert.equal(largeBlocks(exact).get('menu').draft.waitForCommand, true)
  const rows = [
    row('order', null, exact),
    row('store', catalog),
    row('payments', [start('/pay'), end]),
  ]
  assert.deepEqual(inspect(rows, 'order'), [])
})

test('a mixed menu only checks its local wait_message replies for interceptions', () => {
  assert.equal(largeBlocks(mixed).get('menu').draft.options[1].external, true)
  const rows = [row('order', mixed), row('store', catalog)]
  assert.deepEqual(inspect(rows, 'order'), [])
  assert.deepEqual(inspect(rows, 'store'), [])
  const collision = row('payments', [start('/pay'), end])
  for (const id of ['order', 'payments']) {
    const issues = inspect([...rows, collision], id)
    assert.equal(issues.length, 1)
    assert.equal(issues[0].workflowId, id)
    assert.equal(issues[0].severity, 'error')
    assert.match(issues[0].message, /\/pay/)
  }
  const intercepted = row('other', [
    start('/other', 'wait'),
    createBlock('command', 'wait', { command: '/cancel', scope: 'run', next: 'end' }),
    end,
  ])
  const warnings = inspect([...rows, intercepted], 'order')
  assert.equal(warnings.length, 1)
  assert.equal(warnings[0].severity, 'warning')
  assert.match(warnings[0].message, /\/cancel/)
})

test('renaming a published entry only affects external buttons when the rename is published', () => {
  for (const graph of [exact, mixed]) {
    const rows = [row('order', graph), row('store', catalog, [start('/shop'), end])]
    assert.deepEqual(inspect(rows, 'order'), [])
    const issues = inspect(rows, 'store')
    assert.equal(issues.length, 1)
    assert.equal(issues[0].severity, 'warning')
    assert.equal(issues[0].workflowId, 'order')
    assert.equal(issues[0].blockId, 'menu')
    assert.match(issues[0].message, /\/catalog/)
  }
})
