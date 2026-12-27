import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import { createBlock, indexComponentPorts } from '../src/studio/scenarios/lifecycle.ts'
import { readGraph } from '../src/studio/scenarios/workflow.ts'

test('Destination picker searches the full block and keeps special and disabled choices', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, watch: null, ws: false },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  t.after(async () => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
    await vite.close()
  })
  const load = (name) => vite.ssrLoadModule('/src/studio/' + name + '.tsx')
  const { LocaleProvider } = await load('locale')
  const { DestinationPicker, DestinationList, emptyDestination, matchingDestinations } = await load(
    'scenarios/DestinationPicker',
  )
  const { targetItems } = await load('scenarios/DestinationLabel')
  const { Target, Primitive } = await load('scenarios/Primitive')
  const { ButtonCommand } = await load('scenarios/ButtonCommand')
  const { ScenarioCommands } = await load('scenarios/ScenarioCommandsContext')
  const { Destination, BlockContext } = await load('scenarios/blocks/fields')
  const text =
    'Чтобы подтвердить бронирование, проверьте дату и время в письме, затем откройте вложенный счёт.'
  const graph = readGraph(
    [
      createBlock('send_message', 'receipt', { definition: { title: 'Бронь' }, text }),
      createBlock('send_message', 'cancel', { text: 'Отменить бронирование' }),
    ],
    'ru',
  )
  const targets = targetItems(graph)
  assert.doesNotMatch(targets[0].label, /счёт/)
  const items = [
    emptyDestination((ru) => ru, 'end'),
    { id: 'new', label: 'Новое сообщение', icon: 'newMessage' },
    { id: 'lost', label: 'Старый блок', disabled: true },
    ...targets,
  ]
  const filter = (query) => matchingDestinations(items, query).map((entry) => entry.id)
  assert.equal(matchingDestinations(items, '  '), items)
  assert.deepEqual(filter('счет   СООБЩЕНИЕ\nбронь'), ['receipt'])
  assert.deepEqual(filter('Send_message бронирование'), ['receipt', 'cancel'])
  assert.deepEqual(filter('отменить'), ['cancel'])
  assert.match(matchingDestinations(items, 'счет')[0].step.hint, /^…счёт/)
  assert.equal(targets[0].step.hint, text)
  assert.deepEqual(filter('Завершить'), [''])
  assert.deepEqual(filter('новое'), ['new'])
  assert.deepEqual(filter('нет совпадений'), [])

  for (const locale of ['ru', 'en']) {
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: () => locale },
    })
    const props = { label: 'После ответа', value: 'receipt', items, onChange: () => {} }
    const render = (component, options = {}) =>
      renderToStaticMarkup(h(LocaleProvider, {}, h(component, { ...props, ...options })))
    const catalog = [
      { workflowId: 'shipping', name: '/shipping', command: '/shipping' },
      { workflowId: 'account', name: '/profile · /settings', command: '/settings' },
    ]
    const withCatalog = (child) =>
      renderToStaticMarkup(
        h(
          LocaleProvider,
          {},
          h(
            ScenarioCommands,
            { catalog, workflowId: 'shipping', blocks: [] },
            h(BlockContext.Provider, { value: { targets } }, child),
          ),
        ),
      )
    const action = withCatalog(h(ButtonCommand, { value: '/settings', onChange() {} }))
    const branch = withCatalog(
      h(Destination, {
        ...props,
        value: '',
        required: true,
        allowMessage: true,
        scenarios: { command: '/settings', choose() {} },
      }),
    )
    for (const markup of [action, branch]) {
      assert.match(markup, /\/profile · \/settings/)
      assert.match(markup, locale === 'ru' ? /Сценарий · \/settings/ : /Workflow · \/settings/)
      assert.doesNotMatch(markup, /<input/)
    }
    const own = withCatalog(h(ButtonCommand, { value: '/shipping', onChange() {} }))
    assert.match(own, /<input[^>]+value="\/shipping"/)
    assert.match(
      withCatalog(h(ButtonCommand, { value: '/', onChange() {} })),
      locale === 'ru' ? /Выберите сценарий или команду/ : /Choose a workflow or command/,
    )
    const simple = render(Target, { options: graph, empty: 'required' })
    const grouped = renderToStaticMarkup(
      h(
        LocaleProvider,
        {},
        h(
          BlockContext.Provider,
          { value: { targets } },
          h(Destination, { ...props, allowMessage: true }),
        ),
      ),
    )
    for (const form of [simple, grouped]) {
      assert.match(form, /<button[^>]*aria-haspopup="dialog"[^>]*data-studio-select=""/)
      assert.match(form, /aria-label="После ответа"/)
      assert.match(form, /Бронь/)
    }
    const trigger = render(DestinationPicker)
    assert.match(trigger, /<button[^>]*data-studio-select=""/)
    assert.match(trigger, /aria-label="После ответа"/)
    assert.match(trigger, /Бронь/)
    assert.doesNotMatch(trigger, /Отменить бронирование/)
    const ru = locale === 'ru'
    const end = ru ? /Завершить сценарий/ : /End workflow/
    const endIcon = /lucide-circle-stop/
    const last = createBlock('send_message', 'last', { text: 'Thank you!' })
    const entry = createBlock('command', 'entry', {
      command: '/start',
      scope: 'entry',
      next: last.id,
    })
    const question = createBlock('wait_message', 'question', { next: last.id })
    const primitive = (block, blocks) =>
      render(Primitive, {
        block,
        blocks,
        options: readGraph(blocks, locale),
        onNext: () => {},
      })
    const serviceBlock = createBlock('survey_form', 'survey', { version: 1, on: {} })
    const editable = render(Primitive, {
      block: serviceBlock,
      blocks: [serviceBlock, last],
      options: readGraph([serviceBlock, last], locale),
      componentPorts: indexComponentPorts([
        JSON.stringify({ name: 'survey_form', version: 1, ports: ['completed', 'error'] }),
      ]),
    })
    assert.match(editable, /aria-label="completed"/)
    assert.match(editable, /aria-label="error"/)
    assert.equal(editable.match(/lucide-circle-stop/g)?.length, 2)
    assert.doesNotMatch(editable, /Остановить с ошибкой|Stop with an error/)
    const onlyEnd = primitive(last, [entry, last])
    const withChoice = primitive(last, [entry, question, last])
    const large = (options) =>
      renderToStaticMarkup(
        h(
          LocaleProvider,
          {},
          h(
            BlockContext.Provider,
            { value: { targets } },
            h(Destination, { ...props, value: '', ...options }),
          ),
        ),
      )
    for (const form of [onlyEnd, withChoice]) {
      assert.match(form, ru ? />Далее</ : />Next</)
      assert.match(form, ru ? /Добавить следующий блок/ : /Add next block/)
      assert.doesNotMatch(form, /Конец сценария|End of workflow/)
    }
    assert.match(onlyEnd, /<div data-studio-select=""/)
    assert.doesNotMatch(onlyEnd, /aria-label="(?:Далее|Next)"/)
    assert.match(withChoice, /<button[^>]*aria-label="(?:Далее|Next)"/)
    const localized = emptyDestination((a, b) => (ru ? a : b), 'end')
    const menu = render(DestinationList, { value: '', items: [localized, items[1], ...targets] })
    assert.match(menu, /lucide-message-square-plus/)
    for (const form of [onlyEnd, withChoice, large({}), menu]) {
      assert.match(form, end)
      assert.match(form, endIcon)
    }
    for (const form of [
      large({ required: true }),
      large({ failure: true }),
      render(Target, { value: '', options: graph, empty: 'required' }),
    ]) {
      assert.doesNotMatch(form, endIcon)
      assert.doesNotMatch(form, end)
    }
    const request = createBlock('http', 'get', { method: 'GET', url: 'https://example.org' })
    const httpForm = primitive(request, [request])
    assert.equal(httpForm.match(/lucide-circle-stop/g)?.length, 1)
    assert.equal(httpForm.split(ru ? 'Остановить с ошибкой' : 'Stop with an error').length, 3)
    assert.match(render(DestinationPicker, { disabled: true }), /<button[^>]*disabled=""/)
    const list = render(DestinationList)
    assert.match(list, /role="combobox"/)
    assert.match(list, locale === 'ru' ? /Поиск по блокам/ : /Search blocks/)
    assert.equal(list.match(/role="option"/g).length, items.length)
    const active = list.match(/aria-activedescendant="([^"]+)"/)[1]
    assert.ok(list.includes('id="' + active + '" role="option" aria-selected="true"'))
    assert.match(list, /role="option"[^>]*aria-disabled="true"/)
    const empty = render(DestinationList, { items: [] })
    assert.doesNotMatch(empty, /aria-activedescendant/)
    assert.match(empty, locale === 'ru' ? /Ничего не найдено/ : /No matches/)
  }
})
