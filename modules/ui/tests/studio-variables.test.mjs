import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import {
  availableVariables,
  replyVariables,
  serviceDialogVariables,
  writes,
} from '../src/studio/scenarios/cel/variables.ts'
import { messageView } from '../src/studio/scenarios/cel/display.ts'
import { buildLargeBlock, emptyLargeBlock } from '../src/studio/scenarios/blocks/model.ts'

const block = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
const entry = (next) => block('entry', 'command', { command: '/book', scope: 'entry', next })
const reply = block('reply', 'send_message', { text: 'OK' })
const list = (blocks, registry) =>
  new Map(
    availableVariables(blocks, 'reply', 'ru', 'value', undefined, registry).map((item) => [
      item.path,
      item,
    ]),
  )

test('A service shares optional dialog keys, never run-local answers, profiles or customer values', () => {
  const other = [
    entry('read'),
    block('read', 'wait_message', { saveAs: 'address', next: 'update' }),
    block('update', 'set', {
      assign: [
        { var: 'state.temp', op: 'toggle' },
        { var: 'dialog.visits', op: 'increment', value: 1 },
        { var: 'dialog.shipping.city', op: 'set', value: '"NOT_A_REAL_CUSTOMER"' },
        { var: 'dialog.removed', op: 'unset' },
        { var: 'client.name', op: 'set', value: '"HIDDEN"' },
      ],
    }),
  ]
  const registry = serviceDialogVariables([other])
  const current = [entry('reply'), reply]
  const vars = list(current, registry)
  assert.deepEqual([...vars.keys()].sort(), ['dialog.shipping.city', 'dialog.visits', 'event.text'])
  assert.equal(vars.get('dialog.shipping.city').label, 'shipping.city')
  assert.equal(vars.get('dialog.shipping.city').group, 'Переменные диалога')
  assert.equal(vars.get('dialog.shipping.city').optional, true)
  assert.equal(vars.get('dialog.visits').kind, 'number')
  assert.doesNotMatch(
    JSON.stringify([...vars.values()]),
    /NOT_A_REAL_CUSTOMER|address|client|temp|HIDDEN/,
  )
  assert.deepEqual([...list(current, serviceDialogVariables([])).keys()], ['event.text'])
  assert.equal(
    messageView('City {{ dialog.shipping.city }}', [], 'en').text,
    'City ‹shipping.city›',
  )
})

test('Conflicting service declarations widen the inferred type, a local write or unset takes precedence', () => {
  const registry = serviceDialogVariables([
    [block('one', 'set_value', { ref: 'dialog.vip', value: 1 })],
    [block('two', 'set_value', { ref: 'dialog.vip', value: true })],
  ])
  assert.equal(list([entry('reply'), reply], registry).get('dialog.vip').kind, 'any')
  const overwritten = list(
    [
      entry('update'),
      block('update', 'set_value', { ref: 'dialog.vip', value: 'new', next: 'reply' }),
      reply,
    ],
    registry,
  )
  assert.equal(overwritten.get('dialog.vip').kind, 'string')
  assert.equal(overwritten.get('dialog.vip').optional, false)
  const removed = list(
    [
      entry('clear'),
      block('clear', 'set', { assign: [{ op: 'unset', var: 'dialog.vip' }], next: 'reply' }),
      reply,
    ],
    registry,
  )
  assert.equal(removed.has('dialog.vip'), false)
  assert.equal(registry.get('dialog.vip').kind, 'any')
})

test('A named modern Question and a saved Choice are text values, never arbitrary inferred API data', () => {
  const question = {
    ...emptyLargeBlock('question', 'ask', 'reply'),
    text: 'City?',
    variable: 'dialog.city',
  }
  const blocks = [entry('ask'), ...buildLargeBlock(question).replacement, reply]
  const vars = list(blocks)
  assert.equal(vars.get('dialog.city').kind, 'string')
  assert.equal(vars.get('dialog.city').optional, false)
  assert.equal(serviceDialogVariables([blocks]).get('dialog.city').kind, 'string')
  const assign = (value) =>
    writes('set', { assign: [{ var: 'state.choice', op: 'set', value }] })[0].kind
  assert.equal(assign('{"/yes":"да","/no":"нет"}[event.text]'), 'string')
  assert.equal(assign('{"/yes":true,"/no":"нет"}[event.text]'), 'any')
  assert.equal(assign('[1, 2]'), 'list')
  assert.equal(assign('{"a":1}'), 'object')
  assert.equal(assign('steps.request.result.body.items'), 'any')
})

test('Message attachments use numeric CEL indexes and corresponding ref paths only after a reply', () => {
  const blocks = [entry('ask.file'), block('ask.file', 'wait_message', { next: 'reply' }), reply]
  const vars = list(blocks)
  const head = 'steps["ask.file"].result.files[0].'
  const keys = [...vars.keys()]
    .filter((key) => key.startsWith(head))
    .map((key) => key.slice(head.length))
  assert.deepEqual(keys.sort(), ['id', 'kind', 'mimeType', 'name', 'size'])
  for (const key of keys) {
    const item = vars.get(head + key)
    assert.equal(item.rawReference, 'ask.file.result.files.0.' + key)
    assert.equal(item.optional, true)
    assert.equal(item.kind, key === 'size' ? 'number' : 'string')
  }
  assert.deepEqual(
    availableVariables(blocks, 'ask.file', 'en').map((v) => v.path),
    ['event.text'],
  )
})

test('a question may write its own name or a later answer without exposing future values to expressions', () => {
  const blocks = [
    entry('ask'),
    block('ask', 'send_message', { text: 'City?', next: 'wait' }),
    block('wait', 'wait_message', { saveAs: 'city', next: 'confirm' }),
    block('confirm', 'wait_message', { saveAs: 'confirmation', next: 'change' }),
    block('change', 'wait_message', { saveAs: 'city', next: 'reply' }),
    reply,
  ]
  const destinations = replyVariables(blocks, 'ru', true)
  assert.deepEqual(
    destinations.map((v) => v.rawReference),
    ['input.city', 'input.confirmation'],
  )
  assert.deepEqual(
    availableVariables(blocks, 'ask', 'ru').map((v) => v.path),
    ['event.text'],
  )
  assert.equal(destinations[0].group, 'Ответы')
  assert.ok(destinations.every((v) => v.kind === 'string'))
})

test('text reply destinations respect saveAs, workflow boundaries, types and nested names', () => {
  const other = [
    block('other', 'wait_message', { saveAs: 'privateAnswer' }),
    block('name', 'set_value', { ref: 'dialog.name', value: 'Chris' }),
    block('counter', 'add_value', { ref: 'dialog.balance', value: 1 }),
    block('flag', 'set_value', { ref: 'dialog.enabled', value: true }),
    block('local', 'set_value', { ref: 'state.private', value: 'own' }),
  ]
  const catalog = serviceDialogVariables([other])
  const current = [
    block('wait', 'wait_message', { saveAs: 'name' }),
    block('local', 'set_value', { ref: 'state.name', value: { ref: 'wait.result.text' } }),
    block('nested', 'set_value', { ref: 'input.shipping.city', value: 'Paris' }),
    block('amount', 'set_value', { ref: 'state.amount', value: 1 }),
    block('removed', 'set', { assign: [{ var: 'input.old', op: 'unset' }] }),
    block('invalid', 'set_value', { ref: 'dialog.items.0', value: 'item' }),
    block('long', 'set_value', { ref: 'input.' + 'a'.repeat(65), value: 'x' }),
  ]
  const direct = replyVariables(current, 'en', true, catalog)
  assert.deepEqual(
    direct.map((v) => v.rawReference),
    ['input.name'],
  )
  const full = replyVariables(current, 'en', false, catalog)
  assert.deepEqual(full.map((v) => v.rawReference).sort(), [
    'dialog.name',
    'input.' + 'a'.repeat(65),
    'input.name',
    'input.shipping.city',
    'state.name',
  ])
  assert.deepEqual(
    full
      .filter((v) => v.label === 'name')
      .map((v) => v.group)
      .sort(),
    ['Answers', 'Dialog variables', 'Run variables'],
  )
  assert.doesNotMatch(
    JSON.stringify(full),
    /Chris|Paris|event|result|private|enabled|balance|amount/,
  )
  assert.deepEqual(replyVariables([], 'en', false), [])
  assert.deepEqual([...catalog.keys()].sort(), ['dialog.balance', 'dialog.enabled', 'dialog.name'])
})

test('The write picker isolates namespaces and never offers output fields or event data as writable keys', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  t.after(async () => {
    await vite.close()
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
  })
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const { ServiceVariables } = await vite.ssrLoadModule(
    '/src/studio/scenarios/cel/ServiceVariables.tsx',
  )
  const { VariableName, VariableMenu, useVariables, useWritableVariables } =
    await vite.ssrLoadModule('/src/studio/scenarios/cel/VariablePicker.tsx')
  const current = [
    entry('ask'),
    block('ask', 'wait_message', { saveAs: 'city', next: 'reply' }),
    reply,
  ]
  const other = [block('set', 'add_value', { ref: 'dialog.balance', value: 1 })]
  function Check({ locale, menu }) {
    const scope = { blocks: current, blockId: 'reply' }
    const inputs = useWritableVariables(scope, 'input')
    const dialog = useWritableVariables(scope, 'dialog')
    const names = useVariables(scope)
    const early = { ...scope, blockId: 'entry' }
    assert.deepEqual(useWritableVariables(early, 'input'), [])
    for (const mode of ['saveAs', 'reply']) {
      const choices = useWritableVariables(early, mode)
      assert.deepEqual(
        choices.map((v) => v.rawReference),
        ['input.city'],
      )
    }
    assert.deepEqual(
      inputs.map((item) => item.label),
      ['city'],
    )
    assert.equal(inputs[0].group, locale === 'ru' ? 'Ответы' : 'Answers')
    assert.deepEqual(
      dialog.map((item) => item.label),
      ['balance'],
    )
    assert.deepEqual(useWritableVariables(scope, 'event'), [])
    assert.deepEqual(useWritableVariables(scope, 'state'), [])
    assert.equal(names.find((v) => v.path === 'steps.ask.result.text').sourceKind, 'wait')
    if (menu)
      return h(VariableMenu, {
        variables: names,
        onPick: () => {},
        selected: menu === 'results' ? 'steps.ask.result.text' : undefined,
      })
    return h(VariableName, {
      variables: dialog,
      area: 'dialog',
      label: 'Store in',
      value: 'balance',
      onChange: () => {},
    })
  }
  for (const locale of ['ru', 'en']) {
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: () => locale },
    })
    const render = (menu) =>
      renderToStaticMarkup(
        h(
          LocaleProvider,
          {},
          h(ServiceVariables, { blocks: [current, other] }, h(Check, { locale, menu })),
        ),
      )
    const html = render()
    const data = render('data')
    assert.match(data, locale === 'ru' ? /Результаты блоков/ : /Block outputs/)
    assert.match(data, locale === 'ru' ? /Ответы/ : /Answers/)
    assert.match(data, locale === 'ru' ? /Переменные диалога/ : /Dialog variables/)
    assert.match(data, locale === 'ru' ? /Не всегда есть/ : /May be missing/)
    assert.match(data, /city/)
    assert.match(data, /balance/)
    assert.doesNotMatch(data, /steps[.]ask|event[.]text|input[.]city|dialog[.]balance|MIME/)
    const outputs = render('results')
    assert.match(outputs, locale === 'ru' ? /Текст ответа/ : /Reply text/)
    assert.match(outputs, locale === 'ru' ? /Имя первого файла/ : /First file name/)
    assert.doesNotMatch(outputs, /steps[.]ask|event[.]text|balance/)
    assert.match(html, /role="combobox"/)
    assert.match(html, /value="balance"/)
    assert.doesNotMatch(html, /<select|<datalist|steps\.ask|event\.text/)
  }
})
