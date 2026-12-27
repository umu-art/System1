import assert from 'node:assert/strict'
import test from 'node:test'
import {
  celPath,
  insertPath,
  staticPaths,
  templateParts,
} from '../src/studio/scenarios/cel/syntax.ts'
import { availableVariables, resultFields, writes } from '../src/studio/scenarios/cel/variables.ts'
import { inspectExpressions, inspectField } from '../src/studio/scenarios/cel/inspect.ts'

const block = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
const entry = (next) => block('start', 'command', { command: '/start', scope: 'entry', next })
const message = (id, text = 'OK') => block(id, 'send_message', { text })
const vars = (blocks, id, context = 'value', index) =>
  new Map(availableVariables(blocks, id, 'en', context, index).map((v) => [v.path, v]))
const issues = (blocks) =>
  inspectExpressions(blocks, 'en').map((i) => [i.blockId, i.field, i.severity])

test('templates keep maps, quoted closing braces, escapes and unfinished input separate', () => {
  const expressions = [` {"a": {"b": "}}"}}["a"].b `, String.raw` 'it\'s }}' `, ' input.name ']
  const text = '👋 ' + expressions.map((e) => '{{' + e + '}}').join(' / ') + ' {{ state.unfinished'
  const parts = templateParts(text)
  assert.deepEqual(
    parts.map((p) => text.slice(p.start, p.end)),
    [...expressions, ' state.unfinished'],
  )
  assert.deepEqual(
    parts.map((p) => p.closed),
    [true, true, true, false],
  )
  assert.equal(parts.at(-1).end, text.length)
  assert.deepEqual(templateParts('literal { and }}'), [])
})

test('insertion replaces the selected span in plain text, an existing substitution or raw CEL', () => {
  const name = 'input.name'
  const prefix = '👋 '
  const plain = insertPath(prefix + '…!', 'template', name, prefix.length, prefix.length + 1)
  assert.deepEqual(plain, { value: '👋 {{ input.name }}!', caret: '👋 {{ input.name }}'.length })
  const existing = 'Price {{ x + 1 }}'
  const offset = existing.indexOf('x')
  const result = insertPath(existing, 'template', 'state.price', offset, offset + 1)
  assert.equal(result.value, 'Price {{ state.price + 1 }}')
  assert.equal(result.caret, offset + 'state.price'.length)
  assert.equal(insertPath('{{ ', 'template', name, 3, 3).value, '{{ input.name }}')
  assert.deepEqual(insertPath('x > 0', 'expression', 'state.n', 0, 1), {
    value: 'state.n > 0',
    caret: 7,
  })
})

test('static path scanning respects quoted keys, comments, guarded lookups and local macro names', () => {
  const keys = ['steps', 'order-42."item"', 'result', 'for', '1']
  const path = celPath(keys)
  assert.equal(path, String.raw`steps["order-42.\"item\""].result["for"]["1"]`)
  assert.deepEqual(staticPaths(path), [keys])
  const expression = [
    'input.name.trim() + "steps.fake.result" // steps.comment.result',
    " + steps['v1.request'].result.body.label",
    ' + dialog.rows.map(value, value.label).join(",")',
  ].join('\n')
  assert.deepEqual(staticPaths(expression), [
    ['input', 'name'],
    ['steps', 'v1.request', 'result', 'body', 'label'],
    ['dialog', 'rows'],
  ])
  assert.deepEqual(
    inspectField([], 'ru', 'has(steps.missing) || steps[StateKey].ok', 'expression', 'predicate'),
    [],
  )
})

test('a join distinguishes guaranteed writes from path-specific data and ignores unreachable or future steps', () => {
  const blocks = [
    entry('ask'),
    block('ask', 'wait_message', { saveAs: 'name', next: 'fork' }),
    block('fork', 'condition', {
      cases: [{ expr: 'event.text == "yes"', next: 'cost' }],
      default: 'skip',
    }),
    block('cost', 'set_value', { ref: 'state.cost', value: 50, next: 'left' }),
    block('left', 'send_message', { text: 'Details', next: 'join' }),
    block('skip', 'set_value', { ref: 'dialog.skipped', value: true, next: 'join' }),
    block('join', 'send_message', { text: 'Continue', next: 'later' }),
    block('later', 'wait_message', { saveAs: 'future', next: 'join' }),
    block('unreachable', 'set_value', { ref: 'state.excluded', value: 'x', next: 'join' }),
  ]
  for (const graph of [blocks, blocks.toReversed()]) {
    const left = vars(graph, 'left')
    assert.equal(left.get('state.cost').optional, false)
    assert.ok(!left.has('dialog.skipped'))
    const joined = vars(graph, 'join')
    assert.equal(joined.get('input.name').optional, false)
    assert.equal(joined.get('steps.ask.result.text').optional, false)
    assert.equal(joined.get('state.cost').optional, true)
    assert.equal(joined.get('dialog.skipped').optional, true)
    for (const path of ['state.excluded', 'input.future', 'steps.later.result.text'])
      assert.ok(!joined.has(path), path)
  }
})

test('results and named variables expose separate raw references and escaped CEL paths', () => {
  const blocks = [
    entry('ask.name-2'),
    block('ask.name-2', 'wait_message', { saveAs: 'for', next: 'confirm' }),
    message('confirm'),
  ]
  const available = vars(blocks, 'confirm')
  assert.equal(available.get('input["for"]').rawReference, 'input.for')
  assert.equal(available.get('event.text').rawReference, 'event.text')
  for (const key of ['text', 'files', 'fileIds']) {
    const result = available.get(`steps["ask.name-2"].result.${key}`)
    assert.equal(result.rawReference, 'ask.name-2.result.' + key)
    assert.equal(result.kind, key === 'text' ? 'string' : 'list')
  }
  assert.deepEqual(
    issues([
      ...blocks,
      block('copy', 'set_value', { ref: 'input.copy', value: { ref: 'ask.name-2.result.text' } }),
      message('price', '{{ steps["ask.name-2"].result.text }}'),
    ]),
    [],
  )
  const ru = availableVariables(blocks, 'confirm', 'ru')
  assert.equal(ru.find((v) => v.rawReference === 'ask.name-2.result.text').label, 'Текст ответа')
})

test('set expressions differ from literal writes, including same-block assignment order and conditional unset', () => {
  const rows = [
    { var: 'state.ready', op: 'set', value: 'true' },
    { var: 'state.title', op: 'set', value: '"Ready"' },
    { var: 'state.count', op: 'increment', value: 1 },
    { var: 'state.lines', op: 'append', value: 'input.name' },
    { var: 'dialog.profile', op: 'merge', value: '{"visited":true}' },
    { var: 'state.optional', op: 'toggle', when: 'state.ready' },
    { var: 'state.title', op: 'unset', when: 'state.ready' },
    { var: 'state.ready', op: 'unset' },
  ]
  const blocks = [
    entry('literal'),
    block('literal', 'set_value', { ref: 'state.literal', value: 'true', next: 'edit' }),
    block('edit', 'set', { assign: rows, next: 'done' }),
    message('done'),
  ]
  const first = vars(blocks, 'edit', 'assignment', 0)
  assert.equal(first.get('state.literal').kind, 'string')
  assert.ok(!first.has('state.ready'))
  const third = vars(blocks, 'edit', 'assignment', 2)
  assert.equal(third.get('state.ready').kind, 'bool')
  assert.equal(third.get('state.title').kind, 'string')
  assert.ok(!third.has('state.count'))
  const done = vars(blocks, 'done')
  assert.ok(!done.has('state.ready'))
  assert.equal(done.get('state.title').optional, true)
  assert.equal(done.get('state.optional').optional, true)
  assert.equal(done.get('state.count').kind, 'number')
  assert.equal(done.get('state.lines').kind, 'list')
  assert.equal(done.get('dialog.profile').kind, 'object')
  assert.equal(
    writes('set', { assign: [{ var: 'state.expr', op: 'set', value: '"a" + "b"' }] })[0].kind,
    'any',
  )
  assert.equal(writes('add_value', { ref: 'dialog.n', value: 1 })[0].kind, 'number')
})

test('a set commits only on success, with different outputs on invalid and conflict routes', () => {
  const blocks = [
    entry('update'),
    block('update', 'set', {
      expect: 'state.version == 2',
      assign: [{ op: 'increment', var: 'state.version', value: 1 }],
      next: 'saved',
      invalid: 'invalid',
      conflict: 'conflict',
    }),
    ...['saved', 'invalid', 'conflict'].map((id) =>
      block(id, 'send_message', { text: id, next: 'join' }),
    ),
    message('join'),
  ]
  const saved = vars(blocks, 'saved')
  assert.equal(saved.get('state.version').optional, false)
  assert.equal(saved.get('steps.update.result.changed').kind, 'list')
  assert.equal(saved.get('steps.update.result.before').kind, 'object')
  assert.ok(!saved.has('steps.update.result.error'))
  assert.deepEqual([...vars(blocks, 'invalid').keys()].sort(), [
    'event.text',
    'steps.update.result.error',
  ])
  assert.deepEqual([...vars(blocks, 'conflict').keys()], ['event.text'])
  assert.equal(vars(blocks, 'join').get('state.version').optional, true)
})

test('poll expressions inspect the current response, downstream steps see the recorded poll outcome', () => {
  const blocks = [
    entry('send'),
    block('send', 'http', {
      method: 'POST',
      url: 'https://jobs.example.test',
      response: { type: 'json' },
      on: { success: 'poll' },
    }),
    block('poll', 'poll_http', {
      request: {
        method: 'GET',
        url: 'https://jobs.example.test/{id}',
        path_params: { id: { $cel: 'steps.send.result.body.id' } },
        response: { type: 'json', files: [{ source: 'response.body.report' }] },
      },
      success_when: 'response.body.ready',
      failure_when: 'response.body.failed',
      on: { success: 'ok', error: 'failed', timeout: 'expired' },
    }),
    message('ok'),
    message('failed'),
    message('expired'),
  ]
  assert.deepEqual(issues(blocks), [])
  for (const context of ['poll', 'httpFile']) {
    const values = vars(blocks, 'poll', context)
    assert.ok(values.has('steps.send.result.body'))
    assert.ok(!values.has('steps.poll.result.body'))
    assert.equal(values.get('response.status').kind, 'number')
    assert.equal(values.get('response.body').rawReference, undefined)
  }
  const ok = vars(blocks, 'ok')
  assert.ok(!ok.has('response.body'))
  assert.ok(!ok.has('steps.poll.result.error'))
  assert.equal(ok.get('steps.poll.result.checks').kind, 'number')
  assert.equal(ok.get('steps.poll.result.fileIds').rawReference, 'poll.result.fileIds')
  for (const id of ['failed', 'expired']) {
    const failure = vars(blocks, id)
    assert.equal(failure.get('steps.poll.result.error').kind, 'string')
    assert.ok(failure.has('steps.poll.result.checks'))
    assert.ok(!failure.has('steps.poll.result.fileIds'))
  }
})

test('file responses supply body.id on success while an invoice error exposes no payment URL', () => {
  const blocks = [
    entry('bill'),
    block('bill', 'create_invoice', {
      amount: { value: '1.00', currency: 'RUB' },
      next: 'download',
      onError: 'failed',
    }),
    block('download', 'http', {
      method: 'GET',
      url: 'https://files.example.test',
      response: { type: 'file' },
      on: { success: 'ok', error: 'failed' },
    }),
    message('failed'),
    message('ok'),
  ]
  const ok = vars(blocks, 'ok')
  assert.equal(ok.get('steps.bill.result.paymentUrl').rawReference, 'bill.result.paymentUrl')
  assert.equal(ok.get('steps.bill.result.amount.value').kind, 'string')
  assert.equal(ok.get('steps.download.result.body.id').kind, 'string')
  assert.ok(!ok.has('steps.download.result.fileIds'))
  const failed = vars(blocks, 'failed')
  assert.equal(failed.get('steps.bill.result.paymentUrl').optional, true)
  assert.ok(!failed.has('steps.download.result.body.id'))
  const direct = blocks.map((b) => (b.id === 'download' ? message('download') : b))
  assert.ok(!vars(direct, 'failed').has('steps.bill.result.paymentUrl'))
})

test('field diagnostics distinguish broken templates, missing step IDs, unknown outputs and opaque components', () => {
  const graph = [
    message('notice'),
    block('reply', 'wait_message', { next: 'notice' }),
    block('external', 'component', { version: 1 }),
  ]
  const check = (source, mode = 'expression', context = 'value') =>
    inspectField(graph, 'en', source, mode, context)
  assert.deepEqual(check('steps.missing.result', 'template'), [])
  assert.deepEqual(check('steps.external.result.unknown'), [])
  assert.deepEqual(check('{{ steps.reply.result.files[0].name }}', 'template'), [])
  assert.deepEqual(check('👋'.repeat(8192)), [])
  assert.match(check('👋'.repeat(8193))[0].message, /8192/)
  for (const text of ['{{', '{{ }}', '{{ steps.missing.result.text }}']) {
    assert.equal(check(text, 'template')[0].severity, 'error')
  }
  const missing = check('steps.gone.result.id + steps.gone.result.text')
  assert.equal(missing.length, 1)
  assert.match(missing[0].message, /gone/)
  for (const expression of [
    'steps.notice.result.text',
    'steps.reply.bad',
    'steps.reply.result.unknown',
    'event.fileIds',
  ]) {
    assert.equal(check(expression)[0].severity, 'warning', expression)
  }
  assert.equal(resultFields('external_component', {}, 'ru'), undefined)
  assert.deepEqual(resultFields('send_message', {}, 'ru'), [])
})

test('inspector attributes errors to editable fields and never evaluates literals or legacy message templates', () => {
  const graph = [
    block('old', 'send_message', { syntaxVersion: 1, text: '{{ steps.missing.result.text }}' }),
    message('new', '{{ steps.missing.result.text }}'),
    block('plain', 'set_value', { ref: 'input.note', value: 'steps.missing.result.text' }),
    block('copy', 'set_value', { ref: 'input.note', value: { ref: 'gone.order.result.text' } }),
    block('payment', 'wait_payment', { paymentId: { ref: 'gone.order.result.paymentId' } }),
    block('link', 'send_message', {
      text: { ref: 'gone.order.result.text' },
      fileIds: ['file', { ref: 'gone.order.result.fileIds.0' }],
      buttons: [{ text: 'Pay', url: { ref: 'gone.order.result.paymentUrl' } }],
    }),
    block('fork', 'condition', {
      cases: [
        { predicate: 'eq', ref: 'gone.order.result.status', value: 'ok', next: 'old' },
        { expr: 'steps.missing.result.status == 200', next: 'new' },
      ],
      default: 'plain',
    }),
  ]
  assert.deepEqual(issues(graph), [
    ['new', 'text', 'error'],
    ['copy', 'value', 'error'],
    ['payment', 'paymentId', 'error'],
    ['link', 'text', 'error'],
    ['link', 'fileIds[1]', 'error'],
    ['link', 'buttons[0].url', 'error'],
    ['fork', 'cases[0].ref', 'error'],
    ['fork', 'cases[1].expr', 'error'],
  ])
})

test('response and list variables are offered and accepted only in their own expression contexts', () => {
  const graph = [
    block('change', 'set', {
      expect: 'steps.unknown.result.valid',
      assign: [
        {
          op: 'update_where',
          var: 'state.items',
          value: 'input.item',
          match: 'it.id == value.id',
          update: 'value',
        },
        { op: 'set', var: 'state.price', value: 'it.price', when: 'response.body.ready' },
        { op: 'increment', var: 'state.n', value: 1, max: 'steps.absent.result.count' },
      ],
    }),
  ]
  const list = vars(graph, 'change', 'listItem', 0)
  for (const name of ['it', 'value']) {
    assert.equal(list.get(name).rawReference, undefined)
    assert.ok(!vars(graph, 'change', 'assignment', 0).has(name))
  }
  assert.deepEqual(issues(graph), [
    ['change', 'expect', 'error'],
    ['change', 'assign[1].value', 'warning'],
    ['change', 'assign[1].when', 'warning'],
    ['change', 'assign[2].max', 'error'],
  ])
})

test('list filters require a boolean and only suggest a supplied value', () => {
  const graph = [
    block('change', 'set', {
      assign: [
        { op: 'remove_where', var: 'state.items', match: 'it.qty == 0' },
        { op: 'update_where', var: 'state.items', value: 5, match: 'it.qty > value', update: 'it' },
        { op: 'remove_where', var: 'state.items', match: '100' },
      ],
    }),
  ]
  const first = vars(graph, 'change', 'listPredicate', 0)
  assert.ok(first.has('it'))
  assert.ok(!first.has('value'))
  assert.ok(vars(graph, 'change', 'listPredicate', 1).has('value'))
  assert.deepEqual(issues(graph), [['change', 'assign[2].match', 'error']])
})

test('poll and file conditions can read response, request bindings cannot, and secret names stay private', () => {
  const graph = [
    block('watch', 'poll_http', {
      success_when: 'response.body.done',
      failure_when: 'steps.absent.result.failed',
      request: {
        method: 'GET',
        url: 'https://jobs.example.test/check',
        query: { check: { $cel: 'response.body.id' } },
        headers: { Authorization: { $secret: 'private_key', prefix: 'Bearer ' } },
        response: {
          type: 'json',
          files: [{ source: 'response.body.url' }, { source: 'steps.missing.result.url' }],
        },
      },
    }),
    block('submit', 'http', {
      method: 'POST',
      url: 'https://jobs.example.test/request',
      response: { type: 'text' },
      body: { type: 'json', value: { lines: [{ id: { $cel: 'steps.unknown.result.id' } }] } },
    }),
  ]
  assert.deepEqual(issues(graph), [
    ['watch', 'failure_when', 'error'],
    ['watch', 'request.response.files[1].source', 'error'],
    ['watch', 'request.query', 'warning'],
    ['submit', 'body', 'error'],
  ])
  assert.doesNotMatch(JSON.stringify(inspectExpressions(graph, 'ru')), /private_key|Bearer/)
})

test('removing a known writer warns on nested reads, leaving unrelated or still-written values alone', () => {
  const before = [
    block('write', 'set', {
      assign: [
        { op: 'merge', var: 'dialog.customer', value: '{"name":"N"}' },
        { op: 'increment', var: 'state.visits', value: 1 },
      ],
    }),
  ]
  const current = [
    block('replacement', 'add_value', { ref: 'state.visits', value: 1 }),
    message('greet', '{{ dialog.customer.name }} {{ state.visits }} {{ dialog.other }}'),
  ]
  assert.deepEqual(inspectExpressions(current, 'en'), [])
  const warnings = inspectExpressions(current, 'en', before)
  assert.equal(warnings.length, 1)
  assert.equal(warnings[0].severity, 'warning')
  assert.equal(warnings[0].blockId, 'greet')
  assert.equal(warnings[0].field, 'text')
  assert.match(warnings[0].message, /dialog\.customer/)
})

test('an ambiguous graph never leaks values from a different step with the same ID', () => {
  const input = block('step', 'wait_message', { saveAs: 'typed', next: 'view' })
  const blocks = [input, { ...input, metadata: '{' }, message('view')]
  assert.deepEqual([...vars(blocks, 'view').keys()], ['event.text'])
  assert.deepEqual(inspectExpressions(blocks, 'ru'), [])
})

test('a macro-local steps name does not suppress missing-step diagnostics after the macro closes', () => {
  const expr = 'input.rows.map(steps, steps.qty).size() > 0 && steps.deleted.result.ok'
  assert.deepEqual(staticPaths(expr), [
    ['input', 'rows'],
    ['steps', 'deleted', 'result', 'ok'],
  ])
  const found = inspectField([], 'en', expr, 'expression', 'predicate')
  assert.equal(found.length, 1)
  assert.equal(found[0].severity, 'error')
  assert.match(found[0].message, /deleted/)
})

test('deleting a parent object hides its former children without hiding similarly named siblings', () => {
  const graph = (operation) => [
    entry('source'),
    block('source', 'set', {
      assign: [
        { var: 'state.customer.name', op: 'set', value: '"Ann"' },
        { var: 'state.customerId', op: 'set', value: '2' },
      ],
      next: 'edit',
    }),
    block('edit', 'set', { assign: [{ var: 'state.customer', ...operation }], next: 'view' }),
    message('view'),
  ]
  for (const op of [{ op: 'unset' }, { op: 'set', value: 'null' }]) {
    const visible = vars(graph(op), 'view')
    assert.ok(!visible.has('state.customer.name'))
    assert.equal(visible.get('state.customerId').kind, 'number')
  }
  const conditional = vars(graph({ op: 'unset', when: 'state.archived' }), 'view')
  assert.equal(conditional.get('state.customer.name').optional, true)
  const reset = vars(graph({ op: 'set', value: 'null', when: 'state.archived' }), 'view')
  assert.equal(reset.get('state.customer.name').optional, true)
})

function consistentVariables(graph, target = 'done') {
  const reference = availableVariables(graph, target, 'en')
  const orders = [graph.toReversed(), graph.toSorted((a, b) => a.id.localeCompare(b.id))]
  for (let i = 1; i < graph.length; i++) orders.push(graph.slice(i).concat(graph.slice(0, i)))
  for (const blocks of orders) assert.deepEqual(availableVariables(blocks, target, 'en'), reference)
  return new Map(reference.map((v) => [v.path, v]))
}

test('a longer branch can unset or replace a value even when a shorter branch reaches the join first', () => {
  const graph = [
    entry('init'),
    block('init', 'set', {
      next: 'decision',
      assign: [
        { var: 'state.price', op: 'set', value: 5 },
        { var: 'state.currency', op: 'set', value: '"RUB"' },
        { var: 'state.contact.name', op: 'set', value: '"Anna"' },
      ],
    }),
    block('decision', 'condition', {
      cases: [{ expr: 'dialog.promo', next: 'drop' }],
      default: 'done',
    }),
    block('drop', 'set', {
      next: 'detail',
      assign: [
        { var: 'state.price', op: 'unset' },
        { var: 'state.currency', op: 'set', value: 1 },
        { var: 'state.contact', op: 'unset' },
      ],
    }),
    block('detail', 'send_message', { text: 'Promotional order', next: 'done' }),
    message('done'),
  ]
  const visible = consistentVariables(graph)
  assert.equal(visible.get('state.price').optional, true)
  assert.equal(visible.get('state.price').kind, 'number')
  assert.equal(visible.get('state.currency').optional, false)
  assert.equal(visible.get('state.currency').kind, 'any')
  assert.equal(visible.get('state.contact.name').optional, true)
  assert.ok(!vars(graph, 'detail').has('state.price'))
})

test('both arms write a value, a later common assignment supersedes all earlier types', () => {
  const graph = [
    entry('choose'),
    block('choose', 'condition', {
      cases: [{ expr: 'dialog.isNew', next: 'left' }],
      default: 'right',
    }),
    block('left', 'set_value', { ref: 'state.tier', value: 1, next: 'merge' }),
    block('right', 'set_value', { ref: 'state.tier', value: 'basic', next: 'merge' }),
    block('merge', 'set', {
      assign: [{ var: 'state.tier', op: 'set', value: '"standard"' }],
      next: 'done',
    }),
    message('done'),
  ]
  const joined = consistentVariables(graph, 'merge').get('state.tier')
  assert.equal(joined.kind, 'any')
  assert.equal(joined.optional, false)
  const done = consistentVariables(graph).get('state.tier')
  assert.equal(done.kind, 'string')
  assert.equal(done.optional, false)
})

test('nested loops can weaken earlier guarantees, but a back edge after the edited step cannot add a value', () => {
  const graph = [
    entry('init'),
    block('init', 'set_value', { ref: 'state.selection', value: 'new', next: 'outer' }),
    block('outer', 'condition', {
      cases: [{ expr: 'dialog.finished', next: 'done' }],
      default: 'inner',
    }),
    block('inner', 'condition', {
      cases: [{ expr: 'dialog.retry', next: 'again' }],
      default: 'outer',
    }),
    block('again', 'set', {
      next: 'inner',
      assign: [
        { var: 'state.selection', op: 'unset' },
        { var: 'state.retries', op: 'increment', value: 1 },
      ],
    }),
    block('done', 'send_message', { text: 'Review', next: 'future' }),
    block('future', 'wait_message', { saveAs: 'after', next: 'outer' }),
  ]
  const visible = consistentVariables(graph)
  assert.equal(visible.get('state.selection').optional, true)
  assert.equal(visible.get('state.retries').optional, true)
  assert.equal(visible.get('state.retries').kind, 'number')
  assert.ok(!visible.has('input.after'))
  assert.ok(!visible.has('steps.future.result.text'))
  assert.equal(consistentVariables(graph, 'outer').get('state.selection').optional, false)
})

test('set rollback is still possible when conflict and success share one destination', () => {
  const graph = [
    entry('previous'),
    block('previous', 'set_value', { ref: 'state.keep', value: true, next: 'change' }),
    block('change', 'set', {
      expect: 'dialog.approved',
      assign: [
        { op: 'unset', var: 'state.keep' },
        { op: 'increment', var: 'state.newValue', value: 1 },
      ],
      next: 'done',
      conflict: 'done',
      invalid: 'done',
    }),
    message('done'),
  ]
  const visible = consistentVariables(graph)
  assert.equal(visible.get('state.keep').optional, true)
  assert.equal(visible.get('state.newValue').optional, true)
})

test('reaching an editor via a second entry does not inherit the first entry’s guaranteed data', () => {
  const graph = [
    entry('first'),
    block('first', 'wait_message', { saveAs: 'name', next: 'done' }),
    block('other', 'command', { command: '/skip', scope: 'entry', next: 'done' }),
    message('done'),
  ]
  const visible = consistentVariables(graph)
  assert.equal(visible.get('input.name').optional, true)
  assert.equal(visible.get('steps.first.result.text').optional, true)
})

test('changing message copy preserves exact formulas, labels and duplicate placeholders', async () => {
  const { messageView, editMessage, sourceRange, visibleCaret } = await import(
    '../src/studio/scenarios/cel/display.ts'
  )
  const values = [{ path: 'input.city', label: 'city', group: 'Run input' }]
  const raw = '🌍 {{input.city}} → {{ input.city }}. Cost {{ state.base * 2 }}.'
  const view = messageView(raw, values, 'en')
  assert.equal(view.text, '🌍 ‹city› → ‹city›. Cost ‹Formula 1›.')
  const [a, b, f] = view.marks
  assert.equal(visibleCaret(view, b.to), b.end)
  assert.equal(visibleCaret(view, f.from), f.start)
  assert.deepEqual(sourceRange(view, a.start + 1, a.end - 1), { start: a.from, end: a.to })
  const edit = (start, end, text) =>
    editMessage(
      raw,
      view,
      view.text.slice(0, start) + text + view.text.slice(end),
      start + text.length,
    )
  assert.equal(
    edit(b.start, b.end, 'Vienna').value,
    '🌍 {{input.city}} → Vienna. Cost {{ state.base * 2 }}.',
  )
  assert.equal(
    edit(a.start, a.start, '‹city›').value,
    '🌍 ‹city›{{input.city}} → {{ input.city }}. Cost {{ state.base * 2 }}.',
  )
  assert.equal(
    edit(a.start, a.start + 1, '').value,
    '🌍  → {{ input.city }}. Cost {{ state.base * 2 }}.',
  )
  assert.equal(edit(f.end - 1, f.end, '').value, '🌍 {{input.city}} → {{ input.city }}. Cost .')
  assert.equal(
    edit(a.end, a.end, '\n').value,
    '🌍 {{input.city}}\n → {{ input.city }}. Cost {{ state.base * 2 }}.',
  )
  assert.equal(edit(a.start, f.end, 'Travel').value, '🌍 Travel.')
  assert.equal(
    edit(b.end, f.start, ' • ').value,
    '🌍 {{input.city}} → {{ input.city }} • {{ state.base * 2 }}.',
  )
  assert.equal(messageView('‹city›', values, 'ru').marks.length, 0)
})

test('duplicate variable names are disambiguated, incomplete formulas are still visible', async () => {
  const { messageView } = await import('../src/studio/scenarios/cel/display.ts')
  const values = [
    { path: 'input.name', label: 'name', group: 'Данные запуска' },
    { path: 'dialog.name', label: 'name', group: 'Данные диалога' },
  ]
  const text = '{{ input.name }} + {{ dialog.name }} ⇒ {{ size(dialog.name) + 1 }} {{'
  const view = messageView(text, values, 'ru')
  assert.equal(view.text, '‹Данные запуска · name› + ‹Данные диалога · name› ⇒ ‹Формула 1› {{')
})

test('length labels follow known data types and selected text stays literal even when it looks like a chip', async () => {
  const { messageView, editMessage } = await import('../src/studio/scenarios/cel/display.ts')
  const values = [{ path: 'input.address', kind: 'string', label: 'address' }]
  const raw = 'A {{input.address}} B {{ size(input.address) - 80 }} {{ size(input.other) }}'
  const view = messageView(raw, values, 'ru')
  assert.equal(view.text, 'A ‹address› B ‹Длина address - 80› ‹Формула 1›')
  const mark = view.marks[0]
  assert.equal(
    editMessage(raw, view, view.text, mark.end, mark).value,
    raw.replace('{{input.address}}', '‹address›'),
  )
})
