import assert from 'node:assert/strict'
import test from 'node:test'
import { readGraph } from '../src/studio/scenarios/workflow.ts'

const block = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
test('workflow preserves routes and cycles without inventing edges for inline buttons', () => {
  const steps = readGraph(
    [
      block('a', 'wait_message', { scope: 'entry', next: 'b' }),
      block('b', 'condition', { cases: [{ next: 'a', expr: 'balance > 0' }], default: 'c' }),
      block('c', 'send_message', { buttons: [{ text: 'Back', command: '/start' }] }),
    ],
    'ru',
  )
  assert.equal(steps.get('a').entry, 'Входящее сообщение')
  assert.deepEqual(
    steps.get('b').routes.map((route) => route.target),
    ['a', 'c'],
  )
  assert.equal(steps.get('c').routes.length, 0)
})

test('malformed and ambiguous workflow data is not shown as a valid graph', () => {
  const broken = block('a', 'command', { next: 'missing' })
  assert.equal(readGraph([broken, broken], 'en'), null)
  assert.ok(readGraph([broken], 'en').get('a').invalid)
  assert.ok(readGraph([{ ...broken, metadata: '{' }], 'en').get('a').invalid)
})

test('HTTP inspector omits headers, bodies, paths and query parameters', () => {
  const http = block('a', 'http', {
    url: 'https://api.example.invalid/PRIVATE?token=PRIVATE',
    method: 'POST',
    headers: { authorization: 'PRIVATE' },
    body: 'PRIVATE',
  })
  const step = readGraph([http], 'en').get('a')
  assert.match(step.hint, /api.example.invalid/)
  assert.doesNotMatch(JSON.stringify(step), /PRIVATE/)
})

test('a command waiting inside a graph is not a second entry point', () => {
  const nodes = [
    block('entry', 'command', { command: '/start', scope: 'entry', next: 'wait' }),
    block('wait', 'command', { command: '/next', scope: 'run', next: 'entry' }),
  ]
  for (const [locale, title] of [
    ['ru', 'Команда /start'],
    ['en', 'Command /start'],
  ]) {
    const graph = readGraph(nodes, locale)
    assert.equal(graph.get('entry').title, title)
    assert.equal(graph.get('wait').entry, '')
    assert.equal(graph.get('wait').hint, '/next')
  }
})

test('graph layout keeps the entry first, parallel results and a cycle', async () => {
  const { layout, width, height } = await import('../src/studio/scenarios/layout.ts')
  // The API sorts by id. The trigger may come last, and different outcomes may share a target.
  const blocks = [
    block('a', 'http', { on: { success: 'b', error: 'c', timeout: 'c' } }),
    block('b', 'send_message', { text: 'ok' }),
    block('c', 'wait_message', { next: 'a' }),
    block('z', 'command', { command: '/start', scope: 'entry', next: 'a' }),
  ]
  for (const locale of ['ru', 'en']) {
    const { cards, wires } = await layout(readGraph(blocks, locale))
    assert.equal(cards[0].step.id, 'z')
    assert.equal(cards.length, 4)
    assert.equal(wires.length, 5)
    const shared = wires.filter(({ from, to }) => from === 'a' && to === 'c')
    assert.equal(new Set(shared.map(({ label }) => label.text)).size, 2)
    assert.ok(wires.every(({ path }) => !/NaN|undefined/.test(path)))
    for (const [index, node] of cards.entries()) {
      for (const other of cards.slice(index + 1)) {
        assert.ok(Math.abs(node.x - other.x) >= width || Math.abs(node.y - other.y) >= height)
      }
    }
  }
})
