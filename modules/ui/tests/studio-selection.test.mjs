import test from 'node:test'
import assert from 'node:assert/strict'
import { planRemoval, applyRemoval, removalOptions } from '../src/studio/scenarios/deletion.ts'
import { createBlock, metadata, edit, history, same } from '../src/studio/scenarios/lifecycle.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import { answerLinks, retarget } from '../src/studio/scenarios/blocks/answer.ts'
import { buildLargeBlock, emptyLargeBlock } from '../src/studio/scenarios/blocks/model.ts'
import { replacePath } from '../src/studio/scenarios/cel/syntax.ts'

const start = (id, next) => createBlock('command', id, { scope: 'entry', command: '/' + id, next })
const msg = (id, next, text = id) =>
  createBlock('send_message', id, { text, next, syntaxVersion: 2 })
const remove = (data, ids) => planRemoval(data, project(data, 'ru'), ids, 'ru')
const meta = (blocks, id) => metadata(blocks.find((b) => b.id === id))

test('one delete and undo for a full question and the next message, unrelated paths stay independent', () => {
  const question = buildLargeBlock({
    ...emptyLargeBlock('question', 'q', 'b'),
    text: 'City?',
    variable: 'input.city',
  }).replacement
  const data = [
    start('book', 'q'),
    ...question,
    msg('b', 'end'),
    msg('end'),
    start('help', 'contact'),
    msg('contact', 'agent'),
    msg('agent'),
  ]
  const plan = remove(data, ['q', 'b', 'contact'])
  assert.equal(plan.questions.length, 0)
  const result = applyRemoval(plan, new Map())
  assert.equal(result.length, 4)
  assert.equal(meta(result, 'book').next, 'end')
  assert.equal(meta(result, 'help').next, 'agent')
  const d = edit(undefined, data, result)
  assert.ok(same(history(d).blocks, data))
  assert.ok(same(history(history(d), true).blocks, result))
})
test('branch joins are chosen per entry and never guessed, same destinations collapse', () => {
  const data = [
    start('a', 'if'),
    createBlock('condition', 'if', { cases: [{ expr: 'true', next: 'x' }], default: 'y' }),
    msg('x', 'end'),
    msg('y', 'end'),
    msg('end'),
  ]
  const plan = remove(data, ['if'])
  assert.deepEqual(
    plan.questions.map((q) => q.exits),
    [['x', 'y']],
  )
  assert.throws(() => applyRemoval(plan, new Map()))
  assert.throws(() => applyRemoval(plan, new Map([['if', 'if']])))
  assert.equal(meta(applyRemoval(plan, new Map([['if', 'y']])), 'a').next, 'y')
  const common = remove(data, ['x', 'if', 'y'])
  assert.equal(common.questions.length, 0)
  assert.equal(meta(applyRemoval(common, new Map()), 'a').next, 'end')
})
test('deleting a selected cycle terminates, removing the last block keeps a draft editable', () => {
  const data = [start('a', 'b'), msg('b', 'c'), msg('c', 'b')]
  const plan = remove(data, ['b', 'c'])
  assert.equal(meta(applyRemoval(plan, new Map()), 'a').next, undefined)
  assert.deepEqual(applyRemoval(remove(data, ['a', 'b', 'c']), new Map()), [])
  const loop = remove([start('a', 'b'), msg('b', 'a')], ['b'])
  // The only old exit is the start command itself. Asking the user to
  // choose it would create a loop and leaving an empty picker would trap them.
  assert.equal(loop.questions.length, 0)
  assert.equal(meta(applyRemoval(loop, new Map()), 'a').next, undefined)
})
test('renaming a saved answer preserves text, object literals, macros, and unrelated assignments', () => {
  const from = 'input.city',
    to = 'input.place'
  assert.equal(
    replacePath(
      'has(input.city) && input.city == "input.city" && input.cityId == item.input.city',
      from,
      to,
    ),
    'has(input.place) && input.place == "input.city" && input.cityId == item.input.city',
  )
  assert.equal(
    replacePath('[1].map(input,input.city) + input["city"] // input.city', from, to),
    '[1].map(input,input.city) + input.place // input.city',
  )
  const links = answerLinks(
    [
      msg('1', undefined, 'input.city is {{ input.city }}'),
      msg('2', undefined, 'literal input.city'),
      createBlock('http', 'url', {
        url: 'https://input.city',
        body: { data: { $cel: 'input.city' }, auth: { $secret: 'input.city' } },
      }),
    ],
    from,
    to,
  )
  assert.equal(links.changes.length, 2)
  assert.equal(meta(links.changes, '1').text, 'input.city is {{ input.place }}')
  assert.deepEqual(meta(links.changes, 'url').body, {
    data: { $cel: 'input.place' },
    auth: { $secret: 'input.city' },
  })
  assert.equal(links.shared, false)
  assert.equal(
    answerLinks([createBlock('wait_message', 'w', { saveAs: 'city' })], from, to).shared,
    true,
  )
})
test('renaming a direct saveAs keeps the same wait, rules and retry loop', () => {
  const q = {
    ...emptyLargeBlock('question', 'ask', 'last'),
    text: 'Which city?',
    variable: 'input.place',
    legacy: { checkId: 'check', waitId: 'wait', priority: 10 },
    rules: [
      {
        id: 'retry',
        type: 'max',
        argument: '20',
        source: 'input.city',
        message: '{{ size(input.city) }}',
      },
    ],
  }
  const blocks = buildLargeBlock(q).replacement.map((b) => retarget(b, 'input.city', 'input.place'))
  assert.equal(meta(blocks, 'wait').saveAs, 'place')
  assert.equal(meta(blocks, 'wait').priority, 10)
  assert.equal(meta(blocks, 'check').cases[0].expr, 'size(input.place) > 20')
  assert.equal(meta(blocks, 'retry').text, '{{ size(input.place) }}')
  assert.equal(meta(blocks, 'retry').next, 'wait')
  assert.equal(
    project([...blocks, msg('last')], 'ru').groups.get('ask').draft.variable,
    'input.place',
  )
})

test('removing a wait cannot turn a retry into automatic repeat sends', () => {
  // Persistent waits remain separate nodes. An ordinary reply would now
  // be grouped with its prompt and could only be deleted as a Question.
  const data = [
    start('start', 'ask'),
    msg('ask', 'retry'),
    msg('retry', 'reply'),
    createBlock('wait_message', 'reply', { scope: 'run', resetAfterReceive: false, next: 'ask' }),
    msg('end'),
  ]
  const plan = remove(data, ['reply'])
  assert.equal(plan.questions.length, 1)
  assert.deepEqual([...removalOptions(plan, plan.questions[0]).keys()], ['end'])
  for (const id of ['retry', 'start', 'ask', 'reply', ''])
    assert.throws(() => applyRemoval(plan, new Map([['reply', id]])))
  assert.equal(meta(applyRemoval(plan, new Map([['reply', 'end']])), 'retry').next, 'end')
})

test('simultaneous deletions use previous joins to avoid a new cycle', () => {
  // Both waits must be independently selectable on the canvas.
  const data = [
    start('start', 'prompt'),
    msg('prompt', 'answer'),
    createBlock('wait_message', 'answer', {
      scope: 'run',
      resetAfterReceive: false,
      next: 'repeat',
    }),
    msg('repeat', 'confirm'),
    createBlock('wait_message', 'confirm', {
      scope: 'run',
      resetAfterReceive: false,
      next: 'prompt',
    }),
    msg('end'),
  ]
  const one = remove(data, ['answer'])
  assert.equal(one.questions.length, 0)
  assert.equal(meta(applyRemoval(one, new Map()), 'prompt').next, 'repeat')
  const both = remove(data, ['answer', 'confirm'])
  assert.equal(both.questions.length, 1)
  assert.deepEqual([...removalOptions(both, both.questions[0]).keys()], ['end'])
  assert.throws(() => applyRemoval(both, new Map([['confirm', 'prompt']])))
})

test('choices for two removed branches cannot send the remaining messages in a circle', () => {
  const fork = (id) =>
    createBlock('condition', id, {
      cases: [{ expr: 'true', next: 'x' }],
      default: 'y',
    })
  const plan = remove(
    [
      start('a', 'one'),
      start('b', 'two'),
      msg('one', 'f'),
      msg('two', 'g'),
      fork('f'),
      fork('g'),
      msg('x'),
      msg('y'),
    ],
    ['f', 'g'],
  )
  const answers = new Map([['f', 'two']])
  assert.ok(removalOptions(plan, plan.joins.get('g')).has('one'))
  assert.ok(!removalOptions(plan, plan.joins.get('g'), answers).has('one'))
  assert.throws(() => applyRemoval(plan, answers.set('g', 'one')))
  assert.equal(meta(applyRemoval(plan, answers.set('g', 'x')), 'two').next, 'x')
})

test('removing the only wait from a counted loop must leave the condition an exit', () => {
  const data = [
    start('start', 'check'),
    createBlock('condition', 'check', {
      cases: [{ expr: 'state.count < 3', next: 'inc' }],
      default: 'wait',
    }),
    createBlock('add_value', 'inc', { ref: 'state.count', value: 1, next: 'check' }),
    createBlock('wait_message', 'wait', { scope: 'run', next: 'inc' }),
    msg('end'),
  ]
  const plan = remove(data, ['wait'])
  assert.equal(plan.questions.length, 1)
  assert.deepEqual([...removalOptions(plan, plan.questions[0]).keys()], ['end'])
  assert.equal(meta(applyRemoval(plan, new Map([['wait', 'end']])), 'check').default, 'end')
})

test('removing the named copy preserves direct replies, distinct reference formats and the retry loop', () => {
  const q = {
    ...emptyLargeBlock('question', 'ask', 'confirm'),
    text: 'Which city?',
    variable: 'input.city',
    legacy: { waitId: 'answer', checkId: 'check', priority: 7 },
    rules: [
      {
        type: 'max',
        source: 'input.city',
        id: 'retry',
        message: 'Length {{ size(input.city) }}',
        version: 2,
        argument: '20',
      },
    ],
  }
  const destination = { waitId: q.legacy.waitId }
  const blocks = buildLargeBlock({ ...q, variable: '' }).replacement.map((b) =>
    b.id === q.id ? b : retarget(b, q.variable, destination),
  )
  const { shared, changes } = answerLinks(
    [
      msg('confirm', 'cost', 'Send to {{ input.city }}?'),
      createBlock('set_value', 'cost', { ref: 'state.shipping', value: { ref: 'input.city' } }),
      msg('other', undefined, 'input.city'),
    ],
    q.variable,
    destination,
  )
  assert.equal(shared, false)
  assert.equal(changes.length, 2)
  assert.equal(meta(blocks, 'answer').saveAs, undefined)
  assert.equal(meta(blocks, 'answer').priority, 7)
  assert.equal(meta(blocks, 'check').cases[0].expr, 'size(event.text) > 20')
  assert.equal(meta(blocks, 'retry').text, 'Length {{ size(steps.answer.result.text) }}')
  assert.equal(meta(blocks, 'retry').next, 'answer')
  assert.equal(meta(changes, 'confirm').text, 'Send to {{ steps.answer.result.text }}?')
  assert.equal(meta(changes, 'cost').value.ref, 'answer.result.text')
  assert.equal(project([...blocks, ...changes], 'en').groups.get('ask').draft.variable, '')
})
