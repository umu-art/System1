import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildLargeBlock,
  emptyLargeBlock,
  largeBlockError,
} from '../src/studio/scenarios/blocks/model.ts'
import {
  createBlock as block,
  metadata,
  redirect,
  replaceBlocks,
  same,
} from '../src/studio/scenarios/lifecycle.ts'
import { project } from '../src/studio/scenarios/projection.ts'

const start = block('command', 'entry', { scope: 'entry', command: '/delivery', next: 'address' })
const question = {
  ...emptyLargeBlock('question', 'address', 'check'),
  text: 'Where should we deliver?',
  variable: 'input.location',
}
const choice = {
  ...emptyLargeBlock('choice', 'check'),
  mode: 'branch',
  text: 'Correct?',
  options: [
    { command: '/yes', text: 'Confirm', target: 'done' },
    { command: '/no', text: 'Change', target: 'change' },
  ],
}
const done = block('send_message', 'done', { text: 'Received' })
const appointment = [
  start,
  ...buildLargeBlock(question).replacement,
  ...buildLargeBlock(choice).replacement,
  block('send_message', 'change', { text: 'Type the new address', next: 'address__wait' }),
  done,
]

test('a second prompt goes to the same question without replaying its text', () => {
  const snapshot = structuredClone(appointment)
  for (const blocks of [appointment, appointment.toReversed()]) {
    const view = project(blocks, 'ru')
    assert.equal(view.steps.size, 5)
    assert.equal(view.steps.get('check').badge, 'choice')
    assert.equal(view.steps.get('address').badge, 'question')
    assert.equal(view.steps.get('change').badge, undefined)
    assert.equal(view.container.get('address__wait'), 'address')
    assert.equal(view.targets.has('address__save'), false)
    assert.equal(view.targets.get('address').title, 'Задать вопрос')
    assert.match(view.targets.get('address__wait').title, /без повтора/)
    const [route] = view.steps.get('change').routes
    assert.equal(route.target, 'address')
    assert.equal(route.label, 'Без повтора вопроса')
    assert.ok(route.alwaysLabel)
    assert.equal(view.outgoing.get('change')[0].target, 'address__wait')
  }
  assert.deepEqual(appointment, snapshot)
})

test('inserting a condition on a return keeps two independently editable entrances', () => {
  const link = project(appointment, 'ru').outgoing.get('change')[0]
  const filter = block('condition', 'askAgain', {
    cases: [{ ref: 'dialog.repeat', predicate: 'eq', value: true, next: 'address' }],
    default: link.target,
  })
  const updated = replaceBlocks(appointment, [], [filter], link)
  const view = project(updated, 'ru')
  assert.equal(view.steps.get('askAgain').kindLabel, 'Переменные диалога')
  assert.equal(view.steps.get('askAgain').hint, 'repeat = да')
  assert.deepEqual(
    view.steps.get('askAgain').routes.map((r) => [r.label, r.target]),
    [
      ['Да', 'address'],
      ['Нет · Без повтора вопроса', 'address'],
    ],
  )
  const outputs = view.outgoing.get('askAgain')
  assert.deepEqual(
    outputs.map((p) => p.target),
    ['address', 'address__wait'],
  )
  const changed = project(redirect(updated, outputs[0], 'done'), 'en')
  assert.deepEqual(
    changed.outgoing.get('askAgain').map((p) => p.target),
    ['done', 'address__wait'],
  )
  assert.equal(changed.groups.get('address').kind, 'question')
})

test('choice exits preserve individual commands even when both point at the question', () => {
  const view = project(appointment, 'en')
  const opts = view.outgoing.get('check')
  const changed = redirect(redirect(appointment, opts[0], 'address'), opts[1], 'address__wait')
  const result = project(changed, 'en')
  assert.deepEqual(
    result.steps.get('check').routes.map((r) => r.label),
    ['Confirm', 'Change · Skip the prompt'],
  )
  const selected = result.groups.get('check')
  assert.equal(largeBlockError(selected.draft, changed, selected.ids), '')
  assert.deepEqual(
    result.outgoing.get('check').map((p) => [p.target, p.path]),
    [
      ['address', ['cases', 0, 'next']],
      ['address__wait', ['cases', 1, 'next']],
    ],
  )
  // A path to the save itself skips input. It must never look like a normal question.
  const unsafe = redirect(changed, opts[1], 'address__save')
  assert.equal(project(unsafe, 'en').groups.has('address'), false)
})

test('a single button labels its branch. Saving a value uses a plain continuation', () => {
  const draft = { ...choice, options: [choice.options[0]] }
  const view = project([...buildLargeBlock(draft).replacement, done], 'ru')
  assert.equal(view.steps.get('check').kindLabel, 'Переход по кнопке')
  assert.deepEqual(view.steps.get('check').routes, [
    { label: 'Confirm', target: 'done', alwaysLabel: true },
  ])
  const save = { ...draft, mode: 'save', variable: 'input.accepted', next: 'done' }
  const other = project([...buildLargeBlock(save).replacement, done], 'ru')
  assert.equal(other.steps.get('check').kindLabel, 'Сохранить ответ')
  assert.deepEqual(other.steps.get('check').routes, [{ label: 'Далее', target: 'done' }])
})

test('a lone error exit is labelled and retains its source path', () => {
  const request = emptyLargeBlock('web', 'submit')
  request.request.url = 'https://delivery.example.test/request'
  request.error = 'done'
  const view = project([...buildLargeBlock(request).replacement, done], 'en')
  assert.deepEqual(view.steps.get('submit').routes, [
    { label: 'Request failed', target: 'done', alwaysLabel: true },
  ])
  assert.deepEqual(view.outgoing.get('submit')[0].path, ['on', 'error'])
})

const reserve = emptyLargeBlock('web', 'reserve', 'done')
reserve.request.url = 'https://delivery.example.test/reserve'
reserve.request.method = 'POST'
reserve.error = reserve.timeout = 'failure'
Object.assign(reserve.poll, {
  id: 'track',
  enabled: true,
  successWhen: 'response.body.complete == true',
  error: 'failure',
  timeout: 'failure',
})
reserve.poll.request.url = 'https://delivery.example.test/status'
const [request, status] = buildLargeBlock(reserve).replacement
const failure = block('send_message', 'failure', { text: 'Unable to reserve' })

test('a status check on success joins its request regardless of IDs, preserving all five outcomes', () => {
  const graph = [status, done, failure, request]
  const view = project(graph, 'ru')
  assert.equal(view.steps.get('reserve').kindLabel, 'С проверкой статуса')
  assert.equal(view.steps.has('track'), false)
  const group = view.groups.get('reserve')
  assert.deepEqual(group.ids, ['reserve', 'track'])
  assert.equal(largeBlockError(group.draft, graph, group.ids), '')
  assert.ok(same(graph, replaceBlocks(graph, group.ids, buildLargeBlock(group.draft).replacement)))
  const outputs = view.outgoing.get('reserve')
  assert.deepEqual(
    outputs.map((p) => [p.source, p.path[1]]),
    [
      ['track', 'success'],
      ['reserve', 'error'],
      ['reserve', 'timeout'],
      ['track', 'error'],
      ['track', 'timeout'],
    ],
  )
  for (const chosen of outputs) {
    const updated = redirect(graph, chosen, chosen.target === 'done' ? 'failure' : 'done')
    for (const p of outputs) {
      const original = metadata(graph.find((b) => b.id === p.source))
      const after = metadata(updated.find((b) => b.id === p.source))
      assert.equal(original.on[p.path[1]] === after.on[p.path[1]], p !== chosen)
    }
  }
})

test('unrelated routes and unsupported settings leave status and request independently visible', () => {
  const graph = [request, status, done, failure]
  const other = block('command', 'also', { command: '/status', scope: 'entry', next: 'track' })
  const interim = block('send_message', 'notice', { text: 'Please wait', next: 'track' })
  const extra = block('poll_http', 'track', { ...metadata(status), futureOption: true })
  const link = (key) => ({ source: 'reserve', path: ['on', key] })
  for (const blocks of [
    [...graph, other],
    redirect([...graph, interim], link('success'), 'notice'),
    redirect(graph, link('timeout'), 'track'),
    [request, extra, done, failure],
  ]) {
    const view = project(blocks, 'en')
    assert.deepEqual(view.groups.get('reserve').ids, ['reserve'])
    assert.ok(view.steps.has('track'))
    if (blocks.includes(interim)) assert.equal(view.steps.get('notice').hint, 'Please wait')
  }
})

test('shortened paths preserve literals, formulas and mixed variable scopes', () => {
  const formula = 'dialog.code == "dialog.code" || size(input.code) > 2'
  const view = project(
    [
      block('condition', 'test', { cases: [{ expr: formula, next: 'done' }], default: 'done' }),
      block('set_value', 'caption', { ref: 'input.code', value: 'dialog.code' }),
      block('set', 'assign', {
        assign: [
          { var: 'state.code', op: 'set', value: 1 },
          { var: 'dialog.code', op: 'set', value: 2 },
        ],
      }),
      done,
    ],
    'en',
  )
  assert.equal(view.steps.get('test').hint, formula)
  assert.equal(view.steps.get('caption').hint, 'code → "dialog.code"')
  assert.equal(view.steps.get('caption').kindLabel, 'Answers')
  assert.equal(view.steps.get('assign').hint, 'state.code, dialog.code')
})

test('A branch comparison reads like the editor in both languages, without changing the original formula or target', () => {
  const command = block('command', 'start', { scope: 'entry', command: '/order', next: 'values' })
  const values = block('set', 'values', {
    assign: [
      { op: 'set', var: 'state.total', value: 150 },
      { op: 'set', var: 'dialog.balance', value: 100 },
      { op: 'set', var: 'input.city', value: '"Moscow"' },
    ],
    next: 'gate',
  })
  const expr = 'dialog.balance >= state.total && input.city.startsWith("M")'
  const gate = block('condition', 'gate', { cases: [{ expr, next: 'done' }], default: 'done' })
  const graph = [command, values, gate, done]
  const before = structuredClone(graph)
  const ru = project(graph, 'ru')
  const en = project(graph, 'en')
  assert.equal(ru.steps.get('gate').hint, 'balance ≥ total и city начинается с "M"')
  assert.equal(en.steps.get('gate').hint, 'balance ≥ total and city starts with "M"')
  assert.equal(ru.steps.get('gate').routes[0].condition, ru.steps.get('gate').hint)
  assert.equal(ru.raw.get('gate').routes[0].condition, expr)
  assert.deepEqual(
    ru.steps.get('gate').routes.map((r) => r.label),
    ['Да', 'Нет'],
  )
  assert.deepEqual(graph, before)
  const branches = block('condition', 'gate', {
    cases: [
      { expr: '!has(dialog.balance)', next: 'done' },
      { expr: 'dialog.balance >= state.total', next: 'done' },
      { expr: 'input.city.trim().size() < 3', next: 'done' },
    ],
    default: 'done',
  })
  const view = project([command, values, branches, done], 'ru')
  assert.deepEqual(
    view.steps.get('gate').routes.map((r) => r.label),
    ['balance отсутствует', 'balance ≥ total', 'Ветка 3', 'Иначе'],
  )
  assert.deepEqual(
    view.outgoing.get('gate').map((p) => p.path),
    [['cases', 0, 'next'], ['cases', 1, 'next'], ['cases', 2, 'next'], ['default']],
  )
  assert.equal(view.steps.get('gate').routes[2].condition, 'input.city.trim().size() < 3')
})
