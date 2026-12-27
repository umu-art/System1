import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createBlock } from '../src/studio/scenarios/lifecycle.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import { filterTargets, routingIssues } from '../src/studio/scenarios/routing.ts'

const entry = (next) => createBlock('command', 'start', { scope: 'entry', command: '/start', next })
const message = (id, next) => createBlock('send_message', id, { text: id, next })
const wait = (id, next) => createBlock('wait_message', id, { scope: 'run', next, saveAs: id })
const targets = (blocks, source) => filterTargets(blocks, source, project(blocks, 'ru').targets)

test('/start cannot send the greeting again directly or via the entry command', () => {
  const graph = [entry('welcome'), message('welcome'), message('end')]
  assert.deepEqual([...targets(graph, 'welcome').keys()], ['end'])
  assert.deepEqual(routingIssues(graph, 'ru'), [])
  for (const next of ['welcome', 'start']) {
    const issues = routingIssues([entry('welcome'), message('welcome', next)], 'ru')
    assert.equal(issues.length, 1)
    assert.equal(issues[0].blockId, 'welcome')
    assert.equal(issues[0].severity, 'error')
  }
})

test('exclude indirect repeats and missing destinations without losing other branches', () => {
  const graph = [
    entry('a'),
    message('a', 'b'),
    createBlock('add_value', 'b', { ref: 'state.count', value: 1, next: 'c' }),
    message('c'),
    message('other'),
  ]
  const options = project(graph, 'en').targets
  options.set('gone', options.get('other'))
  assert.deepEqual([...filterTargets(graph, 'c', options).keys()], ['other'])
  assert.equal(options.size, 6)
  const loop = graph.map((b) => (b.id === 'c' ? message('c', 'a') : b))
  assert.equal(routingIssues([...loop, message('d', 'd')], 'en').length, 2)
})

test('a reply, run command or payment breaks automatic repetition', () => {
  for (const pause of [
    wait('pause', 'prompt'),
    createBlock('command', 'pause', { scope: 'run', command: '/again', next: 'prompt' }),
    createBlock('wait_payment', 'pause', { onCanceled: 'prompt', onSucceeded: 'end' }),
  ]) {
    const graph = [entry('prompt'), message('prompt', 'pause'), pause, message('end')]
    assert.ok(targets(graph, 'prompt').has('pause'))
    assert.ok(targets(graph, 'pause').has('prompt'))
    assert.deepEqual(routingIssues(graph, 'ru'), [])
  }
})

test('allow editing a prior answer, including a shared wait reached from another prompt', () => {
  const graph = [
    entry('ask'),
    message('ask', 'answer'),
    wait('answer', 'confirm'),
    message('confirm', 'choice'),
    wait('choice', 'edit'),
    message('edit', 'answer'),
  ]
  assert.ok(targets(graph, 'edit').has('answer'))
  assert.ok(targets(graph, 'edit').has('ask'))
  assert.deepEqual(routingIssues(graph, 'ru'), [])
})

test('a counted loop has an exit, evaluating the same condition against itself does not', () => {
  const check = (next) =>
    createBlock('condition', 'check', {
      cases: [{ expr: 'state.count < 3', next }],
      default: 'end',
    })
  const increment = createBlock('add_value', 'inc', { ref: 'state.count', value: 1, next: 'check' })
  const graph = [entry('check'), check('inc'), increment, message('end')]
  assert.ok(targets(graph, 'check').has('inc'))
  assert.ok(targets(graph, 'inc').has('check'))
  assert.ok(!targets(graph, 'check').has('check'))
  assert.deepEqual(routingIssues(graph, 'ru'), [])
  assert.equal(routingIssues([entry('check'), check('check'), message('end')], 'ru').length, 1)
})

test('rechecking the same value after a message loops, regardless of which link is edited last', () => {
  const graph = [
    entry('check'),
    createBlock('condition', 'check', {
      cases: [{ expr: 'dialog.balance > 0', next: 'notify' }],
      default: 'end',
    }),
    message('notify', 'check'),
    message('end'),
  ]
  assert.ok(!targets(graph, 'check').has('notify'))
  assert.ok(!targets(graph, 'notify').has('check'))
  assert.equal(routingIssues(graph, 'ru')[0].blockId, 'check')
})
