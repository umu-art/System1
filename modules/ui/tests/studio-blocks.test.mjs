import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  buildLargeBlock,
  emptyLargeBlock,
  largeBlockError,
  largeBlocks,
  newOption,
  newRule,
  rubles,
} from '../src/studio/scenarios/blocks/model.ts'
import { switchBody } from '../src/studio/scenarios/blocks/web.ts'
import { inspectExpressions } from '../src/studio/scenarios/cel/inspect.ts'
import { redirect, replaceBlocks, same } from '../src/studio/scenarios/lifecycle.ts'
import { applyRemoval, planRemoval } from '../src/studio/scenarios/deletion.ts'
import { writes } from '../src/studio/scenarios/cel/variables.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import { readGraph } from '../src/studio/scenarios/workflow.ts'

const catalog = readFileSync(
  new URL('../../../api/src/workflow-blocks.schema.yaml', import.meta.url),
  'utf8',
)
const types = new Map(
  [
    ...catalog.matchAll(
      /^          - type: (\w+)\n[\s\S]*?^            schema: \|-\n(              \{[\s\S]*?^              \})/gm,
    ),
  ].map(([, type, data]) => [type, JSON.parse(data)]),
)
const step = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
const message = (id, text = id) => step(id, 'send_message', { text })
const metadata = (blocks, id) => JSON.parse(blocks.find((b) => b.id === id).metadata)
const change = (blocks, id, patch) =>
  blocks.map((b) => (b.id === id ? step(id, b.type, { ...JSON.parse(b.metadata), ...patch }) : b))
const finish = message('finish')
const sorted = (blocks) => [...blocks].sort((a, b) => a.id.localeCompare(b.id))

function verify(draft, others = []) {
  assert.equal(largeBlockError(draft, others), '')
  const built = buildLargeBlock(draft)
  const blocks = sorted([...others, ...built.replacement])
  const graph = readGraph(blocks, 'ru')
  assert.ok(graph)
  for (const b of built.replacement) {
    assert.equal(graph.get(b.id).invalid, false, b.id)
    const m = JSON.parse(b.metadata)
    const schema = types.get(b.type)
    assert.ok(schema, b.type)
    for (const name of Object.keys(m))
      assert.ok(Object.hasOwn(schema.properties, name), b.type + '.' + name)
    for (const name of schema.required ?? []) assert.ok(Object.hasOwn(m, name), b.type + '.' + name)
  }
  const group = largeBlocks(blocks).get(draft.id)
  assert.equal(group.kind, draft.kind)
  assert.deepEqual(group.ids, built.ids)
  assert.deepEqual(group.outputs, built.outputs)
  for (const o of group.outputs)
    assert.equal(
      o.path.reduce((value, key) => value[key], metadata(blocks, o.source)),
      o.target,
    )
  assert.deepEqual(
    inspectExpressions(blocks, 'ru').filter((i) => i.severity === 'error'),
    [],
  )
  const replay = buildLargeBlock(group.draft)
  assert.ok(
    same(
      replay.replacement,
      blocks.filter((b) => group.ids.includes(b.id)),
    ),
  )
  assert.equal(largeBlockError(group.draft, blocks, group.ids, 'en'), '')
  return { blocks, group }
}

test('question writes only after the first matching error has been handled and the reply is valid', () => {
  const q = {
    ...emptyLargeBlock('question', 'ask', 'finish'),
    text: 'Напишите адрес.',
    variable: 'input.order.address',
  }
  const check = (type, argument) => ({
    ...newRule(q.id),
    type,
    argument,
    message: 'Уточните адрес',
  })
  q.rules = [
    check('empty', ''),
    check('min', '3'),
    check('max', '130'),
    check('contains', 'кв."'),
    check('expression', 'event.text == "?"'),
  ]
  const { blocks, group } = verify(q, [finish])
  const wait = metadata(blocks, 'ask__wait')
  assert.equal(wait.saveAs, undefined)
  const condition = metadata(blocks, wait.next)
  assert.deepEqual(
    condition.cases.map((c) => c.expr),
    [
      'event.text.trim() == ""',
      'size(event.text) < 3',
      'size(event.text) > 130',
      'event.text.contains("кв.\\"")',
      'event.text == "?"',
    ],
  )
  for (const c of condition.cases) assert.equal(metadata(blocks, c.next).next, 'ask__wait')
  assert.deepEqual(metadata(blocks, condition.default), {
    ref: 'input.order.address',
    value: { ref: 'ask__wait.result.text' },
    next: 'finish',
  })
  assert.deepEqual(
    group.outputs.map((o) => o.source),
    [condition.default],
  )
  assert.deepEqual(
    group.draft.rules.map((r) => r.type),
    q.rules.map((r) => r.type),
  )
  assert.match(largeBlockError({ ...q, variable: 'input.4address' }, [finish]), /переменной/)
  assert.match(
    largeBlockError({ ...q, rules: [check('min', '8'), check('max', '2')] }, [finish]),
    /длина/,
  )
})

test('a question at the end can be extended without adding a fake final message', () => {
  const d = {
    ...emptyLargeBlock('question', 'address'),
    text: 'Куда доставить?',
    variable: 'dialog.address',
  }
  const { blocks, group } = verify(d)
  assert.equal(blocks.length, 3)
  assert.deepEqual(group.outputs, [])
  assert.deepEqual(group.next, { source: 'address__save', path: ['next'] })
  const linked = redirect([...blocks, finish], group.next, finish.id)
  assert.equal(largeBlocks(linked).get('address').outputs[0].target, finish.id)
})

test('an existing prompt and edit prompt share the same wait, preserving early writes and rules', () => {
  const graph = [
    step('z-entry', 'command', { command: '/order', scope: 'entry', next: 'z-ask' }),
    step('z-ask', 'send_message', { text: 'Адрес', next: 'input' }),
    step('input', 'wait_message', {
      next: 'valid',
      saveAs: 'address',
      priority: 10,
      resetAfterReceive: true,
    }),
    step('valid', 'condition', {
      cases: [{ expr: 'size(input.address) < 5', next: 'error' }],
      default: 'review',
    }),
    step('error', 'send_message', {
      text: 'Укажите полный адрес',
      syntaxVersion: 2,
      next: 'input',
    }),
    step('review', 'send_message', {
      text: '{{ input.address }}',
      buttons: [
        { text: 'Да', command: '/ok' },
        { text: 'Исправить', command: '/edit' },
      ],
      syntaxVersion: 2,
      next: 'confirm',
    }),
    step('confirm', 'wait_message', {
      next: 'route',
      saveAs: 'cmd',
      priority: 10,
      resetAfterReceive: true,
    }),
    step('route', 'condition', {
      cases: [
        { predicate: 'eq', ref: 'input.cmd', value: '/ok', next: 'finish' },
        { predicate: 'eq', ref: 'input.cmd', value: '/edit', next: 'a-edit' },
      ],
      default: 'review',
    }),
    step('a-edit', 'send_message', { text: 'Новый адрес?', next: 'input' }),
    finish,
  ]
  for (const blocks of [graph, sorted(graph), sorted(graph).reverse()]) {
    const view = project(blocks, 'ru')
    const question = view.groups.get('z-ask')
    assert.deepEqual(
      question.entries.map((o) => o.id),
      ['z-ask', 'input'],
    )
    assert.equal(view.steps.get('a-edit').routes[0].target, 'z-ask')
    assert.equal(view.outgoing.get('a-edit')[0].target, 'input')
    assert.equal(question.draft.variable, 'input.address')
    assert.equal(question.draft.legacy.priority, 10)
    assert.equal(view.groups.get('review').draft.capture, 'cmd')
    for (const group of view.groups.values()) {
      const encoded = buildLargeBlock(group.draft)
      assert.equal(largeBlockError(group.draft, blocks, group.ids), '')
      assert.ok(same(blocks, replaceBlocks(blocks, group.ids, encoded.replacement)))
    }
    const changed = buildLargeBlock({ ...question.draft, text: 'Адрес доставки?' })
    const updated = replaceBlocks(blocks, question.ids, changed.replacement)
    assert.equal(largeBlocks(updated).get('z-ask').draft.text, 'Адрес доставки?')
    assert.equal(metadata(updated, 'a-edit').next, 'input')
    assert.deepEqual(metadata(updated, 'input'), metadata(graph, 'input'))
    assert.deepEqual(metadata(updated, 'valid'), metadata(graph, 'valid'))
  }
})

test('fifteen choices store one value and expose one common edge', () => {
  const draft = {
    ...emptyLargeBlock('choice', 'genres', 'finish'),
    text: 'Жанр?',
    variable: 'state.genre',
    customValues: true,
    options: Array.from({ length: 15 }, (_, i) => ({
      ...newOption(),
      text: 'Жанр ' + (i + 1),
      value: 'style "' + i + '"',
    })),
  }
  const { blocks, group } = verify(draft, [finish])
  assert.equal(group.outputs.length, 1)
  assert.equal(group.outputs[0].source, 'genres__save')
  assert.deepEqual(
    metadata(blocks, 'genres').buttons,
    draft.options.map(({ text, command }) => ({ text, command })),
  )
  const route = metadata(blocks, 'genres__check')
  assert.equal(route.default, 'genres')
  assert.equal(route.cases.length, 1)
  assert.equal(
    route.cases[0].expr,
    'event.text in ' + JSON.stringify(draft.options.map((o) => o.command)),
  )
  const assignment = metadata(blocks, 'genres__save').assign[0]
  assert.equal(assignment.var, draft.variable)
  const values = JSON.parse(assignment.value.slice(0, -'[event.text]'.length))
  for (const option of draft.options) assert.equal(values[option.command], option.value)
  const reversed = { ...group.draft, options: group.draft.options.toReversed() }
  assert.deepEqual(verify(reversed, [finish]).group.draft.options, reversed.options)
})

test('branching choices link to authored replies without fabricating commands as graph targets', () => {
  const d = {
    ...emptyLargeBlock('choice', 'faq'),
    text: 'Какой вопрос?',
    mode: 'branch',
    options: [
      {
        ...newOption(),
        text: 'Доставка',
        target: { id: 'delivery', text: 'Доставляем по будням.' },
      },
      {
        ...newOption(),
        text: 'Самовывоз',
        target: { id: 'pickup', text: 'Самовывоз по субботам.' },
      },
    ],
  }
  const { blocks, group } = verify(d)
  assert.deepEqual(
    group.outputs.map((o) => o.label),
    ['Доставка', 'Самовывоз'],
  )
  assert.deepEqual(
    group.outputs.map((o) => o.path),
    [
      ['cases', 0, 'next'],
      ['cases', 1, 'next'],
    ],
  )
  assert.deepEqual(
    group.outputs.map((o) => o.target),
    ['delivery', 'pickup'],
  )
  assert.equal(group.ids.includes('delivery'), false)
  assert.equal(metadata(blocks, 'faq__check').default, 'faq')
  assert.equal(metadata(blocks, 'faq__wait').saveAs, undefined)
  const first = step('start', 'command', {
    command: d.options[0].command,
    scope: 'entry',
    next: d.id,
  })
  assert.match(largeBlockError(d, [first]), /Команда/)
  const reroute = redirect([...blocks, finish], group.outputs[1], finish.id)
  assert.deepEqual(
    largeBlocks(reroute)
      .get('faq')
      .outputs.map((o) => o.target),
    ['delivery', 'finish'],
  )
})

test('checkout keeps payment URL and payment ID separate, and all messages outside explicit outcomes visible', () => {
  const d = {
    ...emptyLargeBlock('checkout', 'purchase'),
    amount: '15,7',
    description: 'Доставка',
    text: 'Оплатите заказ',
    button: 'Оплатить',
    paid: { id: 'paid', text: 'Оплата получена' },
    canceled: { id: 'cancel', text: 'Счёт отменён' },
    error: { id: 'error', text: 'Обратитесь к менеджеру' },
  }
  const { blocks, group } = verify(d)
  assert.equal(blocks.length, 6)
  assert.equal(group.ids.length, 3)
  assert.deepEqual(metadata(blocks, 'purchase').amount, { value: '15.70', currency: 'RUB' })
  assert.deepEqual(metadata(blocks, d.messageId).buttons[0].url, {
    ref: 'purchase.result.paymentUrl',
  })
  assert.deepEqual(metadata(blocks, d.waitId).paymentId, { ref: 'purchase.result.paymentId' })
  assert.deepEqual(
    group.outputs.map((o) => o.path[0]),
    ['onSucceeded', 'onCanceled', 'onError'],
  )
  assert.match(largeBlockError({ ...d, canceled: '' }, []), /исхода/)
  for (const value of ['0', '0.00', '0,0', '012', '10000000000', '-1', '2.173', '1e5', '2,'])
    assert.equal(rubles(value), '')
  assert.equal(rubles('9999999999,99'), '9999999999.99')
  assert.equal(rubles('0,01'), '0.01')
  assert.equal(rubles('20'), '20.00')
  const withReceipt = change(blocks, 'purchase', { receipt: { items: [] } })
  assert.equal(largeBlocks(withReceipt).has('purchase'), false)
  const mismatched = change(blocks, d.waitId, { paymentId: { ref: 'other.result.paymentId' } })
  assert.equal(largeBlocks(mismatched).has('purchase'), false)
  assert.equal(
    largeBlocks([
      ...blocks,
      step('bypass', 'command', { scope: 'entry', command: '/link', next: d.messageId }),
    ]).has('purchase'),
    false,
  )
})

test('unknown fields, extra incoming routes, duplicated keys and missing destinations keep raw steps visible', () => {
  const d = {
    ...emptyLargeBlock('question', 'q', 'finish'),
    variable: 'input.answer',
    text: 'Имя?',
  }
  const { blocks } = verify(d, [finish])
  assert.equal(largeBlocks(change(blocks, 'q__wait', { priority: 7 })).size, 0)
  assert.equal(largeBlocks(change(blocks, 'q__wait', { resetAfterReceive: false })).size, 0)
  assert.equal(
    largeBlocks([...blocks, step('side', 'send_message', { text: 'Пойдём', next: 'q__save' })])
      .size,
    0,
  )
  assert.equal(largeBlocks(blocks.filter((b) => b.id !== 'finish')).size, 0)
  assert.equal(largeBlocks([...blocks, blocks[0]]).size, 0)
  assert.equal(
    largeBlocks(
      blocks.map((b) =>
        b.id === 'q' ? { ...b, metadata: b.metadata.replace('{', '{"text":"old",') } : b,
      ),
    ).size,
    0,
  )
  assert.equal(largeBlocks(blocks.map((b) => (b.id === 'q' ? { ...b, metadata: '{' } : b))).size, 0)
})

const parameter = (group, name, value, mode = 'text', prefix = '') => ({
  group,
  name,
  value,
  mode,
  prefix,
})
const request = () => {
  const d = emptyLargeBlock('web', 'create')
  d.request.url = 'https://jobs.example.test/orders'
  return d
}

test('web request retries and asynchronous polling remain independent, each output addresses its actual port', () => {
  const d = request()
  Object.assign(d.request, {
    method: 'POST',
    timeout: '30000',
    body: 'json',
    params: [
      parameter('headers', 'Authorization', 'jobs_key', 'secret', 'Bearer '),
      parameter('query', 'async', 'true', 'json'),
      parameter('body', 'title', 'input.title', 'cel'),
      parameter('body', 'preferences', '{"lang":"ru","repeat":2}', 'json'),
    ],
  })
  d.retry = { attempts: '3', allow: true, delay: '500' }
  Object.assign(d.poll, {
    enabled: true,
    interval: '2500',
    deadline: '120000',
    successWhen: 'response.body.done == true',
    failureWhen: 'response.body.failed == true',
    error: 'pollError',
    timeout: 'deadline',
  })
  Object.assign(d.poll.request, {
    url: 'https://jobs.example.test/orders/{id}',
    params: [parameter('path_params', 'id', 'steps.create.result.body.id', 'cel')],
    files: [
      { source: 'response.body.files.map(f, f.url)', name: '', mimeType: '', kind: 'document' },
    ],
  })
  Object.assign(d, { error: 'requestError', timeout: 'timeout', success: 'finish' })
  const targets = ['requestError', 'timeout', 'pollError', 'deadline', 'finish'].map((id) =>
    message(id),
  )
  const { blocks, group } = verify(d, targets)
  const http = metadata(blocks, d.id)
  assert.deepEqual(http.headers.Authorization, { $secret: 'jobs_key', prefix: 'Bearer ' })
  assert.deepEqual(http.query, { async: true })
  assert.deepEqual(http.body, {
    type: 'json',
    value: { title: { $cel: 'input.title' }, preferences: { lang: 'ru', repeat: 2 } },
  })
  assert.deepEqual(http.retry, { max_attempts: 3, allow_non_idempotent: true, delay_ms: 500 })
  assert.deepEqual(http.on, { success: d.poll.id, error: 'requestError', timeout: 'timeout' })
  const poll = metadata(blocks, d.poll.id)
  assert.deepEqual(poll.request.path_params, { id: { $cel: 'steps.create.result.body.id' } })
  assert.equal(poll.request.method, 'GET')
  assert.equal(poll.request.retry, undefined)
  assert.deepEqual(poll.on, { success: 'finish', error: 'pollError', timeout: 'deadline' })
  assert.deepEqual(
    group.outputs.map((o) => o.source),
    [d.poll.id, d.id, d.id, d.poll.id, d.poll.id],
  )
  assert.equal(group.hint, 'POST jobs.example.test')
  assert.equal(group.next, undefined)
  const ref = message('use', '{{ steps.create__poll.result.body }}')
  assert.match(
    largeBlockError({ ...d, poll: { ...d.poll, enabled: false } }, [...blocks, ref], group.ids),
    /use/,
  )
})

test('a separate notification between submitting a job and polling is never swallowed', () => {
  const d = request()
  d.poll.enabled = true
  d.poll.request.url = 'https://jobs.example.test/status'
  d.poll.successWhen = 'response.body.ok'
  const { group, blocks } = verify(d)
  assert.deepEqual(group.next, { source: d.poll.id, path: ['on', 'success'] })
  const update = [
    ...change(blocks, d.id, { on: { success: 'queued' } }),
    step('queued', 'send_message', { text: 'Заказ готовится', next: d.poll.id }),
  ]
  const projected = project(update, 'ru')
  assert.deepEqual(projected.groups.get(d.id).ids, [d.id])
  assert.equal(projected.steps.get('queued').hint, 'Заказ готовится')
  assert.ok(projected.steps.has(d.poll.id))
})

test('retry bounds, poll bounds and non-idempotent consent are checked before applying', () => {
  const d = request()
  for (const method of ['POST', 'PATCH']) {
    d.request.method = method
    d.retry.attempts = '2'
    assert.match(largeBlockError(d, []), /дублирования/)
    d.retry.allow = true
    const { blocks } = verify(d)
    assert.equal(metadata(blocks, d.id).retry.allow_non_idempotent, true)
    d.retry.allow = false
  }
  d.request.method = 'GET'
  d.retry.delay = '5001'
  assert.match(largeBlockError(d, []), /5000/)
  d.retry.delay = '0'
  d.retry.attempts = '6'
  assert.match(largeBlockError(d, []), /до 5/)
  d.retry.attempts = '1'
  d.request.timeout = '120001'
  assert.match(largeBlockError(d, []), /120000/)
  d.request.timeout = '1'
  d.poll.enabled = true
  d.poll.request.url = 'https://jobs.example.test/poll'
  d.poll.request.timeout = '10001'
  assert.match(largeBlockError(d, []), /10000/)
  d.poll.request.timeout = '10000'
  assert.match(largeBlockError(d, []), /условия/)
  d.poll.successWhen = 'response.status == 200'
  d.poll.interval = '249'
  assert.match(largeBlockError(d, []), /250/)
  d.poll.interval = '60000'
  d.poll.deadline = '3600001'
  assert.match(largeBlockError(d, []), /3600000/)
  d.poll.deadline = '3600000'
  const { blocks } = verify(d)
  assert.equal(metadata(blocks, d.id).retry, undefined)
})

test('unsafe literal credentials, malformed bindings and duplicate headers cannot silently enter a request', () => {
  const d = request()
  for (const url of [
    'http://jobs.example.test',
    'https://client:pwd@jobs.example.test/',
    'https://jobs.example.test/#id',
    'https://jobs.example.test/?api_key=literal',
    'https://jobs.example.test/orders/{id}/',
    'https://jobs.example.test/a{id}',
  ])
    assert.ok(largeBlockError({ ...d, request: { ...d.request, url } }, []), url)
  for (const params of [
    [parameter('headers', 'Authorization', 'hardcoded')],
    [parameter('headers', 'Authorization', 'Key Name', 'secret')],
    [parameter('headers', 'Host', 'other.example.test')],
    [parameter('headers', 'X-Trace', 'one'), parameter('headers', 'X-trace', 'two')],
    [parameter('headers', 'header', '\r\n')],
    [parameter('query', 'key', '[]', 'json')],
    [parameter('query', 'key', '', 'cel')],
    [parameter('path_params', 'unused', 'x')],
  ])
    assert.ok(largeBlockError({ ...d, request: { ...d.request, params } }, []))
  const previouslyAuthored = step(d.id, 'http', {
    url: d.request.url,
    method: 'POST',
    headers: { Authorization: 'literal' },
    response: { type: 'json' },
  })
  assert.equal(largeBlocks([previouslyAuthored]).size, 0)
  assert.doesNotMatch(JSON.stringify(readGraph([previouslyAuthored], 'en').get(d.id)), /literal/)
})

test('JSON body and extraction rules are preserved, unsupported media and unknown metadata stay raw', () => {
  const d = request()
  d.request.method = 'POST'
  d.request.body = 'raw'
  d.request.raw = '[{"item":{"$cel":"input.product"},"count":2}]'
  d.request.files = [
    {
      source: 'response.body.content',
      kind: 'audio',
      encoding: 'base64',
      name: 'voice.mp3',
      mimeType: '',
    },
  ]
  assert.match(largeBlockError(d, []), /извлечения/)
  d.request.files[0].mimeType = 'audio/mpeg'
  const { blocks } = verify(d)
  assert.deepEqual(metadata(blocks, d.id).body.value, JSON.parse(d.request.raw))
  for (const raw of [
    '{',
    '{"item":"one","item":"two"}',
    '{"count":9007199254740993}',
    '{"$cel":""}',
    '{"password":"literal"}',
  ]) {
    d.request.raw = raw
    assert.match(largeBlockError(d, []), /JSON/)
  }
  const multipart = change(blocks, d.id, { body: { type: 'multipart', value: { files: [] } } })
  assert.equal(largeBlocks(multipart).size, 0)
  assert.equal(largeBlocks(change(blocks, d.id, { custom: true })).size, 0)
})

test('file-only replies never pass through the nonempty-only event.text reference resolver', () => {
  const q = { ...emptyLargeBlock('question', 'ask'), text: 'Почта?', variable: 'input.mail' }
  const simple = verify(q).blocks
  assert.equal(metadata(simple, 'ask__save').value.ref, 'ask__wait.result.text')
  q.rules = [{ ...newRule('ask'), message: 'Нужен текст' }]
  const checked = verify(q).blocks
  assert.equal(metadata(checked, 'ask__check').cases[0].expr, 'event.text.trim() == ""')
  const d = { ...emptyLargeBlock('choice', 'menu'), text: 'Услуга?', variable: 'input.service' }
  d.options = d.options.map((o, i) => ({ ...o, text: 'Услуга ' + i }))
  const stored = metadata(verify(d).blocks, d.routeId)
  assert.equal(stored.default, 'menu')
  assert.ok(!JSON.parse(stored.cases[0].expr.slice('event.text in '.length)).includes(''))
  const routed = metadata(
    verify({ ...d, mode: 'branch', options: d.options.map((o) => ({ ...o, target: 'finish' })) }, [
      finish,
    ]).blocks,
    d.routeId,
  )
  assert.equal(routed.default, 'menu')
  assert.ok(routed.cases.every((c) => c.ref === d.waitId + '.result.text' && c.value))
  for (const scope of ['entry', 'run']) {
    const trigger = step('same-command', 'command', {
      scope,
      command: d.options[0].command,
      next: 'menu',
    })
    assert.ok(largeBlockError(d, [trigger]))
    // Do not hide an imported conflicting command from the service-wide release review.
    assert.equal(
      largeBlocks([trigger, ...buildLargeBlock(d).replacement]).get('menu').kind,
      'choice',
    )
  }
})

test('A numeric rule keeps its original reply source, suggested text updates are per occurrence', async () => {
  const { mentions, updateMentions } = await import('../src/studio/scenarios/blocks/mentions.ts')
  const before = {
    ...emptyLargeBlock('question', 'q', 'finish'),
    variable: 'input.street',
    text: 'Up to 90 chars. Delivery costs 90 EUR.',
    legacy: { waitId: 'wait', checkId: 'check' },
    rules: [
      {
        id: 'retry',
        source: 'input.street',
        type: 'max',
        argument: '90',
        message:
          'Entered {{size(input.street)}} out of 90. Shorten by {{size(input.street) - 90}}.',
      },
    ],
  }
  const saved = buildLargeBlock(before)
  const reopened = largeBlocks([...saved.replacement, finish]).get('q').draft
  assert.equal(reopened.rules[0].type, 'max')
  assert.equal(reopened.rules[0].source, 'input.street')
  const after = structuredClone(reopened)
  after.rules[0].argument = '55'
  const graph = [
    ...buildLargeBlock(after).replacement,
    {
      id: 'second',
      type: 'send_message',
      metadata: JSON.stringify({
        text: '90 chars. Price 190.00. https://example.invalid/90',
        next: 'wait',
      }),
    },
    finish,
  ]
  const offers = mentions(reopened, after, graph)
  assert.deepEqual(
    offers.map((o) => o.id),
    ['q', 'q', 'retry', 'retry', 'second'],
  )
  const updated = updateMentions(
    graph,
    offers.filter((_, i) => i !== 1),
  )
  assert.equal(metadata(updated, 'q').text, 'Up to 55 chars. Delivery costs 90 EUR.')
  assert.equal(metadata(updated, 'check').cases[0].expr, 'size(input.street) > 55')
  assert.equal(
    metadata(updated, 'second').text,
    '55 chars. Price 190.00. https://example.invalid/90',
  )
  assert.equal(metadata(updated, 'second').next, 'wait')
  assert.equal(
    metadata(updated, 'retry').text,
    'Entered {{size(input.street)}} out of 55. Shorten by {{size(input.street) - 55}}.',
  )
  assert.deepEqual(metadata(graph, 'q').text, before.text)
})

test('Converting a branch to a shared choice requires a deliberate destination', () => {
  const d = {
    ...emptyLargeBlock('choice', 'faq'),
    mode: 'save',
    variable: 'input.topic',
    text: 'Which?',
    options: [
      { ...newOption(), text: 'One', target: 'a' },
      { ...newOption(), text: 'Two', target: 'b' },
    ],
  }
  const rest = [message('a'), message('b')]
  assert.match(largeBlockError(d, rest), /общий следующий/)
  assert.equal(largeBlockError({ ...d, next: 'b' }, rest), '')
  assert.equal(largeBlockError({ ...d, finishConfirmed: true }, rest), '')
})

test('Request body switching requires confirmation for a lossy change and keeps object values', () => {
  const shared = { group: 'query', name: 'x', value: '7', mode: 'text', prefix: '' }
  const request = { ...emptyLargeBlock('web', 'call').request, body: 'raw', params: [shared] }
  for (const raw of [
    '[{"item":"1"}]',
    'null',
    '{"$cel":"input.cart"}',
    '{"x":2,"x":1}',
    '{"a":{"$secret":"key","extra":1}}',
  ]) {
    for (const to of ['form', 'json', 'none'])
      assert.equal(switchBody({ ...request, raw }, to), null)
  }
  const data = {
    item: '1',
    qty: 2,
    bonus: true,
    shipping: { city: 'X' },
    cost: { $cel: 'state.price' },
    key: { $secret: 'key', prefix: 'Token ' },
  }
  const fields = switchBody({ ...request, raw: JSON.stringify(data) }, 'json')
  assert.deepEqual(fields.params[0], shared)
  assert.deepEqual(JSON.parse(switchBody(fields, 'raw').raw), data)
  assert.equal(switchBody({ ...fields, params: [...fields.params, fields.params[1]] }, 'raw'), null)
  assert.equal(switchBody(fields, 'none'), null)
})

test('a guarded empty reply is a simple rule only when it reads the saved answer and is rebuilt verbatim', () => {
  const expression = (name) =>
    `!has(input.${name}) || input.${name} == null || input.${name}.trim() == ''`
  const draft = {
    ...emptyLargeBlock('question', 'ask', 'finish'),
    text: 'Your city?',
    variable: 'input.city',
    legacy: { waitId: 'wait', checkId: 'check', priority: 10 },
    rules: [
      {
        id: 'retry',
        type: 'expression',
        argument: expression('city'),
        message: 'Please enter a city',
      },
      {
        id: 'other',
        type: 'expression',
        argument: expression('address'),
        message: 'Please enter the address',
      },
    ],
  }
  const { group, blocks } = verify(draft, [finish])
  assert.deepEqual(
    group.draft.rules.map((rule) => rule.type),
    ['empty', 'expression'],
  )
  const edit = buildLargeBlock({ ...group.draft, text: 'Which city?' })
  assert.deepEqual(metadata(edit.replacement, 'check'), metadata(blocks, 'check'))
  assert.deepEqual(metadata(edit.replacement, 'wait'), metadata(blocks, 'wait'))
})

test('Cards show the payment purpose and attachment count without exposing file identifiers', () => {
  const checkout = {
    ...emptyLargeBlock('checkout', 'pay'),
    amount: '500',
    button: 'Pay',
    description: 'Delivery',
    text: 'Invoice',
    paid: { id: 'ok', text: 'Done' },
    canceled: { id: 'cancel', text: 'Canceled' },
    error: { id: 'fail', text: 'Sorry' },
  }
  const files = [crypto.randomUUID(), crypto.randomUUID()]
  const { blocks } = verify({ ...checkout, fileIds: files })
  const card = project(blocks, 'en').steps.get('pay')
  assert.equal(card.hint, 'Delivery')
  assert.doesNotMatch(card.hint, /500|RUB|₽/)
  assert.equal(project(blocks, 'ru').steps.get('pay').hint, 'Delivery')
  assert.equal(card.attachments, 2)
  assert.ok(!JSON.stringify(card).includes(files[0]))
  const message = step('reply', 'send_message', {
    text: 'Your receipts',
    fileIds: { ref: 'ask.result.fileIds' },
  })
  const reply = project([message], 'en').steps.get('reply')
  assert.equal(reply.attachments, 'list')
  assert.ok(!JSON.stringify(reply).includes('ask.result.fileIds'))
})

test('a reply without a named copy flows directly to the selected block or new message', () => {
  const question = { ...emptyLargeBlock('question', 'ask', 'finish'), text: 'Please send a file.' }
  assert.equal(question.variable, '')
  const { blocks, group } = verify(question, [finish])
  assert.equal(group.draft.variable, '')
  assert.equal(group.draft.next, 'finish')
  assert.deepEqual(group.ids, ['ask', 'ask__wait'])
  assert.deepEqual(metadata(blocks, 'ask__wait'), { resetAfterReceive: true, next: 'finish' })
  assert.equal(group.outputs[0].source, 'ask__wait')
  assert.equal(group.outputs[0].target, 'finish')
  assert.equal(largeBlockError({ ...question, next: '' }, [], [], 'en'), '')
  assert.match(
    largeBlockError({ ...question, next: { id: 'thanks', text: '  ' } }, [], [], 'en'),
    /message/,
  )
  const inline = verify({ ...question, next: { id: 'thanks', text: 'Thank you' } })
  assert.equal(inline.group.draft.next, 'thanks')
  assert.equal(metadata(inline.blocks, 'thanks').text, 'Thank you')
  assert.match(
    largeBlockError({ ...question, variable: 'input.' }, [finish], [], 'en'),
    /variable name/,
  )
})

test('ending after a reply survives reopening, adding and deleting the next block', () => {
  const entry = step('start', 'command', { scope: 'entry', command: '/ask', next: 'ask' })
  const edit = step('edit', 'send_message', { text: 'Change?', next: 'wait' })
  for (const [legacy, variable, validate] of [
    [false, '', false],
    [false, '', true],
    [true, '', true],
    [true, 'input.city', true],
  ]) {
    const question = {
      ...emptyLargeBlock('question', 'ask', ''),
      text: 'City?',
      variable,
      legacy: legacy ? { waitId: 'wait', checkId: 'guard', priority: 10 } : undefined,
      rules: validate
        ? [
            {
              id: 'retry',
              type: 'min',
              argument: '3',
              message: 'Try again',
              source: variable || undefined,
            },
          ]
        : [],
    }
    const { blocks, group } = verify(question, legacy ? [entry, edit] : [entry])
    const wait = legacy ? 'wait' : 'ask__wait'
    const source = validate ? (legacy ? 'guard' : 'ask__check') : wait
    const end = metadata(blocks, source)[validate ? 'default' : 'next']
    assert.equal(group.draft.next, '')
    assert.equal(group.next.source, source)
    assert.deepEqual(group.outputs, [])
    assert.equal(metadata(blocks, wait).saveAs, variable ? 'city' : undefined)
    if (legacy) {
      assert.equal(metadata(blocks, 'edit').next, wait)
      assert.equal(metadata(blocks, wait).priority, 10)
    }
    if (validate) assert.equal(metadata(blocks, 'retry').next, wait)
    assert.equal(blocks.find((b) => b.id === end).type, 'set')
    assert.deepEqual(metadata(blocks, end), {
      assign: [{ var: 'state.studioEnd', op: 'unset', when: 'false' }],
    })
    assert.deepEqual(writes('set', metadata(blocks, end)), [])
    assert.equal(project(blocks, 'ru').steps.has(end), false)
    const linked = redirect([...blocks, finish], group.next, finish.id)
    assert.ok(!linked.some((b) => b.id === end))
    const view = project(linked, 'ru')
    assert.equal(view.groups.get('ask').draft.next, finish.id)
    const plan = planRemoval(linked, view, [finish.id], 'ru')
    assert.equal(plan.unsafe, false)
    assert.deepEqual(plan.questions, [])
    assert.ok(same(blocks, applyRemoval(plan, new Map())))
  }
})

test('reconnecting a question never removes a shared or changed terminal action', () => {
  const question = { ...emptyLargeBlock('question', 'ask', ''), text: 'Ready?' }
  const { blocks, group } = verify(question)
  const end = metadata(blocks, 'ask__wait').next
  const modified = change(blocks, end, { assign: [{ var: 'state.city', op: 'unset' }] })
  assert.equal(largeBlocks(modified).get('ask').draft.next, end)
  const shared = [...blocks, step('another', 'send_message', { text: 'Done', next: end })]
  for (const data of [modified, shared]) {
    assert.ok(project(data, 'ru').steps.has(end))
    assert.throws(() => redirect([...data, finish], group.next, finish.id))
  }
})

test('retry rules without a copy rejoin the original wait, then go straight to the continuation', () => {
  const question = {
    ...emptyLargeBlock('question', 'ask', 'finish'),
    text: 'Your code?',
    rules: [{ ...newRule('ask'), type: 'min', argument: '4', message: 'At least 4 characters' }],
  }
  const { blocks, group } = verify(question, [finish])
  assert.equal(group.draft.variable, '')
  assert.equal(group.outputs[0].source, 'ask__check')
  assert.deepEqual(group.outputs[0].path, ['default'])
  const check = metadata(blocks, 'ask__check')
  assert.equal(check.default, 'finish')
  assert.equal(check.cases[0].expr, 'size(event.text) < 4')
  assert.equal(metadata(blocks, check.cases[0].next).next, 'ask__wait')
  assert.ok(!blocks.some((b) => b.type === 'set_value'))
  assert.equal(metadata(blocks, 'ask__wait').saveAs, undefined)
  const named = verify({ ...group.draft, variable: 'dialog.code' }, [finish])
  assert.equal(metadata(named.blocks, 'ask__check').default, 'ask__save')
  assert.equal(metadata(named.blocks, 'ask__save').ref, 'dialog.code')
  assert.equal(largeBlockError(question, named.blocks, named.group.ids), '')
})

test('a separate condition after a question is not mistaken for a retry rule', () => {
  const question = {
    ...emptyLargeBlock('question', 'ask', 'route'),
    text: 'Send a file or a message',
  }
  const branch = step('route', 'condition', {
    cases: [{ expr: 'size(steps.ask__wait.result.fileIds) > 0', next: 'yes' }],
    default: 'no',
  })
  const { group, blocks } = verify(question, [branch, message('yes'), message('no')])
  assert.equal(group.draft.next, 'route')
  assert.deepEqual(group.draft.rules, [])
  assert.equal(project(blocks, 'en').steps.get('route').type, 'condition')
})

test('the editor offers only recipes supported by the manifest and never offers the handoff stub', async () => {
  const { canCreate, unavailableBlock } = await import('../src/studio/scenarios/catalog.ts')
  const available = new Set(types.keys())
  for (const kind of [
    'command',
    'wait_message',
    'question',
    'choice',
    'checkout',
    'web',
    'set',
    'send_message',
    'condition',
  ]) {
    assert.equal(canCreate(kind), false)
    assert.equal(canCreate(kind, available), true)
  }
  assert.equal(canCreate('handoff_support', available), false)
  assert.match(
    unavailableBlock(step('old', 'handoff_support', {}), available, 'ru'),
    /не подключена/,
  )
  assert.match(
    unavailableBlock(step('old', 'no_such_type', {}), available, 'ru'),
    /не поддерживает/,
  )
  assert.equal(
    unavailableBlock(step('club', 'membership', { version: 1 }), available, 'en'),
    undefined,
  )
  available.delete('wait_payment')
  available.delete('wait_message')
  for (const kind of ['question', 'choice', 'checkout'])
    assert.equal(canCreate(kind, available), false)
  assert.equal(canCreate('send_message', available), true)
})
