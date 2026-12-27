import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import { createBlock as block } from '../src/studio/scenarios/lifecycle.ts'

test('Visual branches and free-form boolean expressions remain accessible across modes in both languages', async (t) => {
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
  const { Primitive } = await vite.ssrLoadModule('/src/studio/scenarios/Primitive.tsx')
  function render(row) {
    const source = block('wait_message', 'start', { saveAs: 'city', scope: 'entry', next: 'gate' })
    const condition = block('condition', 'gate', {
      cases: [{ ...row, next: 'sent' }],
      default: 'sent',
    })
    const message = block('send_message', 'sent', { text: 'Hello' })
    return renderToStaticMarkup(
      h(
        LocaleProvider,
        {},
        h(Primitive, {
          block: condition,
          blocks: [source, condition, message],
          options: new Map(),
        }),
      ),
    ).replace(/<select aria-hidden="true"[\s\S]*?<\/select>/g, '')
  }
  for (const locale of ['en', 'ru']) {
    Object.defineProperty(globalThis, 'localStorage', {
      value: { getItem: () => locale },
      configurable: true,
    })
    const ru = locale === 'ru'
    const legacy = render({ ref: 'input.city', predicate: 'eq', value: 'Moscow' })
    assert.match(legacy, ru ? /Ввести формулу/ : /Use a formula/)
    assert.match(legacy, /Moscow/)
    assert.doesNotMatch(legacy, /CEL|<textarea|<select /)
    assert.match(legacy, ru ? /Введите текст/ : /Enter text/)
    assert.match(legacy, ru ? /Если.*Тогда.*Добавить ветку.*Иначе/ : /If.*Then.*Add branch.*Else/)
    const unavailable = render({ ref: 'dialog.old_key', predicate: 'gt', value: 42 })
    assert.match(unavailable, /dialog\.old_key/)
    assert.match(unavailable, ru ? /нет в списке доступных/ : /not listed for this step/)
    assert.match(unavailable, /type="number"[^>]*value="42"/)
    assert.doesNotMatch(unavailable, /Содержит|Contains|<textarea/)
    const empty = render({ expr: 'input.city == null && input.city != "null"' })
    assert.match(empty, ru ? /Пустое значение/ : /Empty value/)
    assert.doesNotMatch(empty, /\(null\)|<textarea/)
    assert.match(empty, ru ? /Выполнены все условия/ : /All conditions match/)
    const group = render({ expr: 'input.city.contains("L") || size(input.city) >= 5' })
    assert.match(group, ru ? /Выполнено хотя бы одно условие/ : /Any condition matches/)
    assert.match(group, ru ? /Содержит/ : /Contains/)
    assert.match(group, ru ? /Длина не меньше/ : /Length at least/)
    assert.doesNotMatch(group, /CEL|<textarea/)
    assert.doesNotMatch(group.replace(/<[^>]*>/g, ''), /input\.city|\|\|/)
    const custom = render({ expr: 'input.city.trim() in ["Colombo", "Galle"]' })
    assert.match(custom, /input.city.trim\(\) in/)
    assert.match(custom, /<textarea/)
    assert.match(custom, ru ? /Примеры формул/ : /Formula examples/)
    assert.match(custom, ru ? /Вставить переменную/ : /Insert variable/)
  }
})
