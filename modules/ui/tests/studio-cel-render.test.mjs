import assert from 'node:assert/strict'
import test from 'node:test'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

test('Studio offers a variable before formula syntax, with readable comparisons and collapsed retry rules in both languages', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  const old = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  t.after(async () => {
    await vite.close()
    if (old) Object.defineProperty(globalThis, 'localStorage', old)
    else delete globalThis.localStorage
  })
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const load = (name) => vite.ssrLoadModule('/src/studio/scenarios/' + name)
  const { LargeBlockForm } = await load('blocks/index.tsx')
  const { ExpressionField } = await load('cel/index.tsx')
  const { Primitive, initial } = await load('Primitive.tsx')
  const { buildLargeBlock, emptyLargeBlock } = await load('blocks/model.ts')
  const base = { userId: 'u', serviceId: 's', workflowId: 'w' }
  const render = (component, props) =>
    renderToStaticMarkup(h(LocaleProvider, {}, h(component, { ...base, ...props })))
  const block = (id, type, m) => ({ id, type, metadata: JSON.stringify(m) })
  const question = {
    ...emptyLargeBlock('question', 'ask', 'check'),
    text: 'Your city?',
    variable: 'input.city',
    legacy: { waitId: 'wait', checkId: 'guard', priority: 10 },
    rules: [
      { id: 'retry', type: 'empty', argument: '', source: 'input.city', message: 'Missing' },
      { id: 'long', type: 'max', argument: '80', source: 'input.city', message: 'Too long' },
    ],
  }
  const blocks = [
    block('entry', 'command', { scope: 'entry', command: '/ask', next: 'ask' }),
    ...buildLargeBlock(question).replacement,
    block('check', 'condition', {
      cases: [{ predicate: 'eq', ref: 'input.city', value: 'London', next: 'reply' }],
      default: 'reply',
    }),
    block('reply', 'send_message', { text: 'Hello {{ input.city }}' }),
  ]
  for (const locale of ['ru', 'en']) {
    const ru = locale === 'ru'
    Object.defineProperty(globalThis, 'localStorage', {
      value: { getItem: () => locale },
      configurable: true,
    })
    const markup = render(LargeBlockForm, { id: 'ask', kind: 'question', blocks })
    assert.match(markup, ru ? /Когда переспросить/ : /When to ask again/)
    assert.match(markup, ru ? /Пустой ответ/ : /Empty reply/)
    assert.match(markup, ru ? /Сохранить ответ в переменную/ : /Save reply to variable/)
    assert.match(markup, /role="combobox"[^>]+value="city"/)
    assert.match(markup, ru ? /aria-label="Выбрать переменную"/ : /aria-label="Choose a variable"/)
    const rename = render(LargeBlockForm, {
      id: 'ask',
      kind: 'question',
      blocks,
      resume: { ...question, variable: 'input.' },
    })
    assert.match(rename, ru ? /Выберите или введите имя/ : /Choose or enter a name/)
    assert.match(rename, ru ? /aria-label="Выбрать переменную"/ : /aria-label="Choose a variable"/)
    assert.doesNotMatch(markup, /Приоритет ожидания|Wait priority|input.city|<datalist/)
    const add = render(LargeBlockForm, { id: 'second', kind: 'question', blocks })
    assert.match(add, ru ? /Сохранить ответ в переменную/ : /Save reply to variable/)
    assert.doesNotMatch(add, /Группа|Group|Имя переменной|Variable name/)
    const closed = render(LargeBlockForm, {
      id: 'ask',
      kind: 'question',
      blocks,
      resume: { ...question, next: '' },
    })
    for (const form of [add, closed]) {
      assert.match(form, ru ? /Завершить сценарий/ : /End workflow/)
      assert.match(form, /lucide-circle-stop/)
      assert.doesNotMatch(form, /Выберите блок|Choose a block|studioEnd/)
    }
    const limited = render(LargeBlockForm, {
      id: 'second',
      kind: 'question',
      blocks,
      types: new Set(['wait_message', 'send_message', 'condition', 'set_value']),
    })
    assert.match(limited, ru ? /Выберите блок/ : /Choose a block/)
    assert.doesNotMatch(limited, /Завершить сценарий|End workflow/)
    const saving = render(LargeBlockForm, {
      id: 'second',
      kind: 'question',
      blocks,
      resume: { ...question, id: 'second', variable: 'input.city', legacy: undefined },
    })
    assert.match(saving, ru ? /До конца запуска/ : /This run only/)
    assert.match(saving, ru ? /В диалоге/ : /Keep in dialog/)
    assert.doesNotMatch(saving, /Группа|Group/)
    assert.doesNotMatch(add, /Run input|Run state|Состояние запуска|Данные запуска/)
    assert.match(markup, ru ? /Больше 80 символов/ : /Over 80 characters/)
    assert.doesNotMatch(markup, /CEL|!has\(|size\(|trim\(/)
    const field = { blockId: 'reply', blocks, label: 'Message' }
    const text = render(ExpressionField, {
      ...field,
      mode: 'template',
      multiline: true,
      value: 'Hello {{ input.city }}',
    })
    assert.match(text, /Hello ‹city›/)
    assert.match(text, ru ? /Изменить формулы/ : /Edit formulas/)
    const plain = render(ExpressionField, { ...field, mode: 'template', value: 'Hello' })
    assert.doesNotMatch(plain, /Формул|формул|Formulas|formula/)
    assert.doesNotMatch(text, /CEL|\{\{|input.city/)
    assert.match(text, ru ? /Вставить переменную/ : /Insert variable/)
    const choice = render(ExpressionField, { ...field, mode: 'expression', value: 'input.city' })
    assert.match(choice, ru ? /Ответы/ : /Answers/)
    assert.doesNotMatch(choice, /CEL|input.city/)
    const advanced = render(ExpressionField, {
      ...field,
      mode: 'expression',
      value: 'size(input.city) + 5',
    })
    assert.match(advanced, /size\(input.city\) \+ 5/)
    const compare = render(Primitive, { block: blocks.at(-2), blocks, options: new Map() })
    assert.match(compare, /London/)
    assert.match(compare, ru ? /Что сравнить/ : /What to compare/)
    const start = render(Primitive, {
      block: initial('condition', 'new'),
      blocks,
      options: new Map(),
    })
    assert.match(start, ru ? /Выберите переменную/ : /Choose a variable/)
    assert.match(start, ru ? /Ввести формулу/ : /Use a formula/)
    assert.doesNotMatch(start, /CEL/)
  }
})
