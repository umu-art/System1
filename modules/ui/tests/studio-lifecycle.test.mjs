import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  affected,
  editableDraft,
  createBlock,
  edit,
  history,
  inspectPlan,
  indexComponentPorts,
  metadata,
  ports,
  rebase,
  redirect,
  removeGroup,
  replaceBlocks,
  same,
  changes,
} from '../src/studio/scenarios/lifecycle.ts'
import { pack, prefix, unpack, recoveries } from '../src/studio/scenarios/drafts.ts'
import { publishOne, rejection } from '../src/studio/scenarios/release.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import {
  changedHandoff,
  publicationProblem,
  unavailableBlock,
} from '../src/studio/scenarios/catalog.ts'
import { applyRemoval, planRemoval } from '../src/studio/scenarios/deletion.ts'

const b = (id, type, m) => createBlock(type, id, m)
const entry = (command = '/help', next = 'hello') =>
  b('start', 'command', { scope: 'entry', command, next })
const hello = (text = 'Welcome', next) => b('hello', 'send_message', { text, next })
const live = [entry(), hello()]
const mine = [entry(), hello('Ask me')]
const support = [entry('/support'), hello('Support')]
const row = (id, live, blocks) => ({
  id,
  title: id,
  live,
  unavailable: false,
  draft: blocks ? edit(undefined, live, blocks) : undefined,
})

const oldHandoff = b('transfer', 'handoff_support', { description: 'Returns', onError: 'fallback' })
const legacy = [
  entry('/returns'),
  hello('What happened?', 'reply'),
  b('reply', 'wait_message', { scope: 'run', next: 'transfer' }),
  oldHandoff,
  b('fallback', 'send_message', { text: 'Write to the team' }),
]
const manifest = new Set(legacy.map((block) => block.type))

test('edits around a legacy handoff publish without altering it or its error route', async () => {
  const updated = [
    entry('/returns'),
    hello('Describe the issue', 'reply'),
    legacy[2],
    b('transfer', 'handoff_support', { onError: 'fallback', description: 'Returns' }),
    b('fallback', 'send_message', { text: 'Contact support' }),
  ]
  const action = row('returns', legacy, updated)
  assert.match(unavailableBlock(oldHandoff, manifest, 'ru'), /ветке «Ошибка»/)
  assert.equal(publicationProblem(updated, legacy, manifest, 'ru'), undefined)
  assert.deepEqual(inspectPlan([action], new Set(['returns']), 'ru'), [])
  let sent
  assert.equal(
    await publishOne(action, {
      read: async () => legacy,
      write: async (_, graph) => {
        sent = graph
        return 'ok'
      },
    }),
    'confirmed',
  )
  assert.deepEqual(
    changes(legacy, sent).map((c) => c.id),
    ['hello', 'fallback'],
  )
  const remote = legacy.with(3, b('transfer', 'handoff_support', { onError: 'other' }))
  assert.equal(
    await publishOne(action, {
      read: async () => remote,
      write: async () => assert.fail('stale graph'),
    }),
    'changed',
  )
})

test('the publication exception is scoped to this workflow, handoff ID, metadata and manifest', () => {
  for (const [before, after] of [
    [null, legacy],
    [live, legacy],
    [legacy, [...legacy, { ...oldHandoff, id: 'copy' }]],
    [
      legacy,
      legacy.with(
        3,
        b('transfer', 'handoff_support', { description: 'Changed', onError: 'fallback' }),
      ),
    ],
    [
      legacy,
      legacy.with(
        3,
        b('transfer', 'handoff_support', { description: 'Returns', onError: 'other' }),
      ),
    ],
    [
      legacy,
      legacy.with(
        3,
        b('transfer', 'handoff_support', {
          description: 'Returns',
          onError: 'fallback',
          next: 'hello',
        }),
      ),
    ],
    [legacy.with(3, { ...oldHandoff, type: 'send_message' }), legacy],
  ]) {
    assert.match(publicationProblem(after, before, manifest, 'en').message, /cannot add or change/)
  }
  const missing = new Set(manifest)
  missing.delete('handoff_support')
  assert.match(publicationProblem(legacy, legacy, missing, 'en').message, /does not support/)
  const unknown = [...legacy, b('x', 'unsupported', {})]
  assert.equal(publicationProblem(unknown, unknown, manifest, 'en').blockId, 'x')
  const terminal = legacy.with(3, b('transfer', 'handoff_support', {}))
  assert.match(unavailableBlock(terminal[3], manifest, 'en'), /will fail/)
  assert.equal(publicationProblem(terminal, terminal, manifest, 'en'), undefined)
})

test('deleting a fallback cannot silently rewire handoff, deleting both is allowed', () => {
  const data = legacy.concat(b('last', 'send_message', { text: 'Done' }))
  const graph = project(data, 'en')
  const remove = (ids) => applyRemoval(planRemoval(data, graph, ids, 'en'), new Map())
  const dangling = remove(['fallback'])
  assert.equal(changedHandoff(dangling, data)?.id, oldHandoff.id)
  assert.equal(publicationProblem(dangling, data, manifest, 'ru').blockId, oldHandoff.id)
  assert.equal(changedHandoff(remove(['transfer']), data), undefined)
  assert.equal(changedHandoff(remove(['transfer', 'fallback']), data), undefined)
})

test('Graph equality ignores server ordering but keeps the priority of cases', () => {
  const first = b('price', 'condition', {
    cases: [
      { expr: 'true', next: 'a' },
      { expr: 'false', next: 'b' },
    ],
    default: 'c',
  })
  const second = b('price', 'condition', {
    default: 'c',
    cases: [
      { next: 'a', expr: 'true' },
      { next: 'b', expr: 'false' },
    ],
  })
  assert(same([first, entry()], [entry(), second]))
  const changed = b('price', 'condition', { default: 'c', cases: metadata(second).cases.reverse() })
  assert(!same([first], [changed]))
  assert.deepEqual(changes([first], [changed])[0].fields, ['cases'])
  assert(!same(null, []))
})

test('Undo and redo each restore the whole edit', () => {
  const proposed = edit(undefined, live, mine)
  const typed = edit(proposed, live, [entry(), hello('human')])
  const undone = history(typed)
  assert.deepEqual(undone.blocks, mine)
  assert.deepEqual(history(undone).blocks, live)
  assert.deepEqual(history(undone, true).blocks, typed.blocks)
  assert.equal(edit(undone, live, [entry()]).future.length, 0)
  assert.equal(edit(edit(undefined, null, mine), live, live).base, null)
})

test('No last writer wins: integrate independent steps and refuse same-step overwrite or delete', () => {
  const remote = [entry('/faq'), hello()]
  assert.deepEqual(rebase(live, mine, remote), {
    conflicts: [],
    blocks: [entry('/faq'), hello('Ask me')],
  })
  assert.equal(rebase(live, mine, mine).conflicts.length, 0)
  assert.deepEqual(rebase(live, mine, [entry()]).conflicts, ['hello'])
  assert.deepEqual(rebase(live, mine, [entry()], new Map([['hello', 'mine']])).blocks, mine)
  assert.deepEqual(rebase(live, mine, [entry()], new Map([['hello', 'live']])).blocks, [entry()])
})

test('Plan overlays a selection over live, excludes unpublished and keeps unselected dependencies', () => {
  const launch = [entry('/start'), hello()]
  const rows = [
    row('intro', live, launch),
    row('faq', support, [entry('/faq'), hello()]),
    row('new', null, mine),
  ]
  assert.deepEqual(affected(rows, new Set(['intro'])), [
    { id: 'intro', blocks: launch },
    { id: 'faq', blocks: support },
  ])
  assert(inspectPlan(rows, new Set(['new']), 'en').some((r) => r.severity === 'error'))
  assert.deepEqual(inspectPlan(rows, new Set(['new', 'intro']), 'en'), [])
  assert(
    inspectPlan([row('bad', null, [entry('/oops', 'missing')])], new Set(['bad']), 'ru').length > 0,
  )
  assert(
    inspectPlan(
      [row('new', null, [b('start', 'wait_message', { scope: 'entry' })])],
      new Set(['new']),
      'en',
    ).some((i) => i.severity === 'error'),
  )
})

test('Changing a service command warns on old buttons, without treating arbitrary buttons as links', () => {
  const button = b('hello', 'send_message', {
    buttons: [
      { text: 'Help', command: '/support' },
      { text: 'Later', command: '/later' },
    ],
  })
  const rows = [
    row('welcome', [entry(), button]),
    row('support', support, [entry('/faq'), hello()]),
  ]
  const issues = inspectPlan(rows, new Set(['support']), 'en')
  assert.equal(issues.length, 1)
  assert.match(issues[0].message, /support/)
  assert.equal(issues[0].severity, 'warning')
})
test('A cycle stays intact. Inserting on a parallel edge changes only that route, never a button', () => {
  const condition = b('c', 'condition', {
    cases: [
      { expr: 'true', next: 'hello' },
      { expr: 'false', next: 'hello' },
    ],
    default: 'c',
  })
  const blocks = [entry('/a', 'c'), condition, hello('reenter', 'c')]
  const port = ports(condition, 'ru')[1]
  const inserted = replaceBlocks(
    blocks,
    [],
    [b('new', 'send_message', { text: 'Clarify', next: 'hello' })],
    port,
  )
  assert.deepEqual(
    ports(inserted[1], 'ru').map((p) => p.target),
    ['hello', 'new', 'c'],
  )
  assert(same(blocks, removeGroup(inserted, ['new'], 'hello', 'en')))
  assert.throws(() => replaceBlocks(blocks, [], [entry('/b')]))
  // Round-tripping a graph is safe. Publishing this immediate cycle is not.
  const issues = inspectPlan([row('a', blocks)], new Set(['a']), 'ru')
  assert.deepEqual(
    issues.map((i) => [i.blockId, i.severity]),
    [['c', 'error']],
  )
})
test('A return to a question can ask again or skip straight to waiting', () => {
  const blocks = [
    entry('/book', 'ask'),
    b('ask', 'send_message', { text: 'New address?', next: 'reply' }),
    b('reply', 'wait_message', { saveAs: 'address', resetAfterReceive: true, next: 'check' }),
    b('check', 'condition', {
      cases: [{ expr: 'size(input.address) < 5', next: 'retry' }],
      default: 'edit',
    }),
    b('retry', 'send_message', { text: 'Include the street', next: 'reply' }),
    b('edit', 'send_message', { text: 'Correct it', next: 'reply' }),
  ]
  const graph = project(blocks, 'en')
  assert(graph.groups.has('ask'))
  const link = graph.outgoing.get('edit')[0]
  assert.equal(link.target, 'reply')
  assert.equal(graph.steps.get('edit').routes[0].target, 'ask')
  assert.equal(graph.steps.get('edit').routes[0].alwaysLabel, true)
  assert.equal(project(redirect(blocks, link, 'ask'), 'en').outgoing.get('edit')[0].target, 'ask')
  assert.equal(project(blocks, 'ru').raw.size, blocks.length)
})
test('HTTP exits and arbitrary component output keys remain distinct', () => {
  const http = b('fetch', 'http', {
    method: 'POST',
    url: 'https://example.invalid',
    on: { error: 'a', timeout: 'b' },
  })
  const full = redirect([http], ports(http, 'ru', true)[0], 'next')[0]
  assert.deepEqual(metadata(full).on, { error: 'a', timeout: 'b', success: 'next' })
  const part = b('hotel', 'component', { on: { ['__proto__']: 'a', 'to.room': 'b' } })
  const changed = redirect([part], ports(part, 'en')[0], 'new')[0]
  assert.equal(metadata(changed).on.__proto__, 'new')
  assert.equal({}.polluted, undefined)
})
test('New API blocks survive reload with only workflow fields and without a server copy', async () => {
  const call = b('req', 'http', {
    url: 'https://example.invalid/orders?source=chat',
    headers: { Authorization: { $secret: 'orders' }, 'X-Region': 'north' },
  })
  const draft = edit(undefined, live, [...mine, { ...call, formValue: 'temporary' }])
  const saved = pack(draft)
  assert.deepEqual(saved, { base: live, blocks: [...mine, call] })
  const restored = await unpack(saved, null)
  assert.deepEqual(restored.missing, [])
  assert.deepEqual(restored.draft.blocks, [...mine, call])
  assert.notEqual(prefix('owner', 'service'), prefix('owner2', 'service'))
  assert.notEqual(prefix('owner', 'service'), prefix('owner', 'other'))
})
test('Only the selected workflow is checked, and changed, missing or identical graphs never trigger a write', async () => {
  const active = row('a', live, mine)
  for (const [current, expected] of [
    [undefined, 'offline'],
    [support, 'changed'],
    [null, 'changed'],
    [mine, 'identical'],
  ]) {
    const outcome = await publishOne(active, {
      read: async (id) => {
        assert.equal(id, 'a')
        if (current === undefined) throw Error()
        return current
      },
      write: async () => assert.fail('Unexpected write'),
    })
    assert.equal(outcome, expected)
  }
})

test('A lost response is verified exactly once and never retried', async () => {
  for (const [outcome, actual] of [
    ['confirmed', mine],
    ['unknown', live],
    ['unknown', null],
  ]) {
    let writes = 0,
      reads = 0
    const result = await publishOne(row('a', live, mine), {
      read: async () => {
        if (++reads > 1 && !actual) throw Error()
        return reads === 1 ? live : actual
      },
      write: async (id, value) => {
        assert.equal(id, 'a')
        assert.deepEqual(value, mine)
        writes++
        throw Error()
      },
    })
    assert.equal(result, outcome)
    assert.equal(reads, 2)
    assert.equal(writes, 1)
  }
})
test('A single release retains unrelated drafts and handles explicit rejection', async () => {
  const rows = [row('a', live, mine), row('b', null, support)]
  const before = structuredClone(rows),
    trace = []
  const actual = new Map([['a', live]])
  const read = async (id) => actual.get(id) ?? null
  assert.equal(await publishOne(rows[0], { read, write: async () => 'refused' }), 'refused')
  assert.equal(
    await publishOne(rows[1], {
      read,
      write: async (id, value) => {
        trace.push(id)
        actual.set(id, value)
        return 'ok'
      },
    }),
    'confirmed',
  )
  assert.deepEqual(trace, ['b'])
  assert.deepEqual(rows, before)
})

test('Changing a message with a button to plain text must not revive the old link after reload', async () => {
  const original = [
    entry(),
    b('hello', 'send_message', {
      text: 'A',
      buttons: [{ text: 'Link', url: 'https://example.invalid/PRIVATE' }],
    }),
  ]
  const saved = await pack(edit(undefined, original, mine))
  assert(!JSON.stringify(saved.blocks).includes('PRIVATE'))
  const restored = await unpack(saved, original)
  assert.deepEqual(restored.draft.blocks, mine)
  assert.deepEqual(restored.draft.base, original)
})
test('A large integer or duplicate key is never rounded away by inserting into a request', () => {
  const original = {
    id: 'opaque',
    type: 'http',
    metadata: '{"body":{"value":9007199254740993},"on":{"success":"hello"}}',
  }
  const rounded = { ...original, metadata: JSON.stringify(JSON.parse(original.metadata)) }
  assert(!same([original], [rounded]))
  assert.throws(() => redirect([original], ports(original, 'ru')[0], 'world'))
})
test('Named components have only their actual exits, even when version is pinned', () => {
  const loyalty = b('card', 'loyalty', { version: 2, on: { confirmed: 'hello' } })
  assert.equal(project([loyalty, hello()], 'en').steps.get('card').routes[0].target, 'hello')
  assert.deepEqual(
    ports(loyalty, 'en', true).map((x) => x.label),
    ['confirmed'],
  )
  const changed = removeGroup([loyalty, hello()], ['hello'], 'new', 'en')
  assert.equal(metadata(changed[0]).on.confirmed, 'new')
})
test('Ending and reconnecting a component exit survives reload without phantom graph edges', async () => {
  const definition = {
    name: 'check_order',
    version: 2,
    description: 'Check the order',
    entry: 'check',
    ports: ['confirmed', 'try.again'],
    blocks: [
      {
        id: 'check',
        type: 'condition',
        metadata: {
          cases: [{ expr: 'true', next: '@confirmed' }],
          default: '@try.again',
        },
      },
    ],
  }
  const catalog = indexComponentPorts([
    'bad json',
    JSON.stringify(definition),
    JSON.stringify({ ...definition, version: 1, ports: ['obsolete'] }),
    JSON.stringify({ ...definition, name: 'another', ports: ['unrelated'] }),
  ])
  const on = { confirmed: 'hello' }
  for (const part of [
    b('order', 'component', { definition, on }),
    b('order', 'check_order', { version: 2, on }),
  ]) {
    const routes = (block) => ports(block, 'en', true, catalog)
    assert.deepEqual(
      routes(part).map((p) => p.label),
      definition.ports,
    )
    const cleared = redirect([part], routes(part)[0], '')[0]
    assert.deepEqual(metadata(cleared).on, {})
    const saved = pack(edit(undefined, [part, hello()], [cleared, hello()]))
    const restored = (await unpack(JSON.parse(JSON.stringify(saved)), null)).draft.blocks[0]
    assert.deepEqual(ports(restored, 'en'), [])
    assert.deepEqual(project([restored, hello()], 'en').steps.get('order').routes, [])
    assert.deepEqual(
      routes(restored).map((p) => [p.label, p.target]),
      [
        ['confirmed', ''],
        ['try.again', ''],
      ],
    )
    assert.deepEqual(redirect([restored], routes(restored)[0], 'hello'), [part])
    assert.deepEqual(metadata(redirect([restored], routes(restored)[1], 'hello')[0]).on, {
      'try.again': 'hello',
    })
  }
})

test('Missing component versions retain existing links without borrowing other versions', () => {
  const part = b('card', 'loyalty', { version: 2, on: { active: 'hello' } })
  const catalog = indexComponentPorts([
    JSON.stringify({ name: 'loyalty', version: 1, ports: ['old'] }),
  ])
  assert.deepEqual(
    ports(part, 'en', true, catalog).map((p) => p.label),
    ['active'],
  )
  const special = b('card', 'component', {
    definition: { ports: ['__proto__', 'constructor', 'error'] },
    on: {},
  })
  const options = ports(special, 'en', true)
  assert.deepEqual(
    options.map((p) => p.target),
    ['', '', ''],
  )
  assert.deepEqual(metadata(redirect([special], options[0], 'hello')[0]).on, {
    ['__proto__']: 'hello',
  })
})

test('An unrelated empty workflow cannot block a valid single release', () => {
  assert.deepEqual(
    inspectPlan([row('old', []), row('item', live, mine)], new Set(['item']), 'en'),
    [],
  )
})
test('HTTP errors stay on the error path when the server reorders its JSON keys', () => {
  const request = b('a', 'http', { on: { error: 'failed', success: 'ok', timeout: 'late' } })
  const graph = project([request], 'en')
  assert.deepEqual(
    graph.steps.get('a').routes.map((r) => [r.label, r.target]),
    [
      ['Success', 'ok'],
      ['Error', 'failed'],
      ['Timeout', 'late'],
    ],
  )
})
test('A saved choice cannot be silently intercepted by the service command of an unselected live workflow', async () => {
  const { emptyLargeBlock, buildLargeBlock } = await import(
    '../src/studio/scenarios/blocks/model.ts'
  )
  const choice = emptyLargeBlock('choice', 'c', 'hello')
  choice.text = 'Genre?'
  choice.variable = 'input.genre'
  choice.options[0].text = 'A'
  choice.options[0].command = '/support'
  choice.options[1].text = 'B'
  const local = [entry('/start', 'c'), ...buildLargeBlock(choice).replacement, hello()]
  const rows = [row('music', null, local), row('help', support, [entry('/help'), hello()])]
  const found = inspectPlan(rows, new Set(['music']), 'en')
  assert(found.some((i) => i.severity === 'error' && i.message.includes('/support')))
  assert.deepEqual(inspectPlan(rows, new Set(['music', 'help']), 'en'), [])
  // An existing collision between two other workflows cannot block a third.
  const other = [row('music', local), row('help', support), row('info', live, mine)]
  assert.deepEqual(inspectPlan(other, new Set(['info']), 'en'), [])
  const incoming = inspectPlan(
    [row('music', local), row('help', null, support)],
    new Set(['help']),
    'en',
  )
  assert.ok(
    incoming.some(
      (i) => i.severity === 'error' && i.workflowId === 'help' && i.blockId === 'start',
    ),
  )
})

test('A damaged device record does not hide other drafts or affect another account', async (t) => {
  const owner = prefix('u', 'service')
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const id = crypto.randomUUID()
  const other = crypto.randomUUID()
  const saved = await pack(edit(undefined, live, mine))
  const records = new Map([
    [owner + id, JSON.stringify({ ...saved, revision: crypto.randomUUID() })],
    [owner + crypto.randomUUID(), '{'],
    [prefix('other', 'service') + other, '{'],
  ])
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      length: records.size,
      key: (i) => [...records.keys()][i],
      getItem: (k) => records.get(k),
    },
  })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
  })
  let errors = 0
  const found = recoveries(owner, () => errors++)
  assert.equal(errors, 1)
  assert.deepEqual([...found.keys()], [id])
  assert.deepEqual((await unpack(found.get(id), live)).draft.blocks, mine)
})

test('A rejected release points only to a candidate block and does not echo private API data', () => {
  const reject = (message) => rejection(422, { error: 'VALIDATION_ERROR', message }, live, 'ru')
  const r = reject('block "hello" metadata: "PRIVATE" invalid')
  assert.equal(r.step, 'hello')
  assert.ok(!r.message.includes('PRIVATE'))
  assert.equal(reject('block "missing" metadata: bad').step, undefined)
  assert.match(reject('Duplicate entry command "/help" in this service').message, /help/)
  assert.match(rejection(403, null, live, 'ru').message, /доступа/)
})

test('Two different edits inside a single question cannot combine a stale hint and a new rule', async () => {
  const { emptyLargeBlock, newRule, buildLargeBlock } = await import(
    '../src/studio/scenarios/blocks/model.ts'
  )
  const form = {
    ...emptyLargeBlock('question', 'ask'),
    text: 'Up to 150',
    variable: 'input.note',
    rules: [{ ...newRule('ask'), type: 'max', argument: '150', message: 'Too long' }],
  }
  const graph = (d) => [entry('/start', 'ask'), ...buildLargeBlock(d).replacement]
  const base = graph(form),
    a = graph({ ...form, text: 'Up to 70' })
  const b = graph({ ...form, rules: [{ ...form.rules[0], argument: '100' }] })
  const pending = rebase(base, a, b)
  assert.deepEqual(pending.conflicts, ['ask'])
  assert(same(rebase(base, a, b, new Map([['ask', 'mine']])).blocks, a))
  assert(same(rebase(base, a, b, new Map([['ask', 'live']])).blocks, b))
  const withRule = graph({
    ...form,
    rules: [...form.rules, { ...newRule('ask'), message: 'Required' }],
  })
  assert.deepEqual(rebase(base, a, withRule).conflicts, ['ask'])
  assert(same(rebase(base, a, withRule, new Map([['ask', 'mine']])).blocks, a))
})

test('Message buttons retain literal links, payment references and custom configuration', async () => {
  const build = (url) =>
    edit(undefined, null, [
      entry(),
      b('hello', 'send_message', { text: 'Pay', buttons: [{ text: 'Pay', url }] }),
    ])
  for (const url of [
    { ref: 'pay_123.result.paymentUrl' },
    'https://example.invalid/pay?order=123',
    { ref: 'pay_123.result.paymentUrl', more: 'custom' },
    { ref: 'input.raw' },
  ]) {
    const draft = build(url)
    assert.deepEqual((await unpack(pack(draft), null)).draft.blocks, draft.blocks)
  }
})

test('An already published graph is not a conflict, even for new or in-memory drafts', () => {
  for (const old of [null, live]) {
    for (const blocks of [
      mine,
      [...mine, b('api', 'http', { url: 'https://provider.invalid/endpoint' })],
    ]) {
      const draft = edit(undefined, old, blocks)
      assert.equal(editableDraft(draft, [...blocks].reverse()), undefined)
      assert.equal(editableDraft(draft, old), draft)
      assert.equal(editableDraft(draft, support), draft)
    }
  }
  const undone = history(edit(undefined, live, mine))
  assert.equal(editableDraft(undone, live), undone)
})

test('Returning to the original end route does not obscure a newer live graph', async () => {
  const start = entry('/help', 'question')
  const question = b('question', 'wait_message', { next: 'hello' })
  const base = [start, question, hello()]
  const linked = edit(undefined, base, [start, question, hello('Welcome', 'question')])
  const reverted = edit(linked, base, [...base].reverse())
  assert.equal(editableDraft(reverted, base), reverted)
  assert.deepEqual(history(reverted).blocks, linked.blocks)
  const { draft } = await unpack(pack(reverted), support)
  assert.equal(editableDraft(draft, support), undefined)
  assert.equal(editableDraft(linked, support), linked)
})
