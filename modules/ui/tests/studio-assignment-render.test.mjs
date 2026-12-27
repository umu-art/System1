import assert from 'node:assert/strict'
import test from 'node:test'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

test('Studio shows only relevant fields and reopens configured variable changes', async (t) => {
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
  const { Primitive } = await vite.ssrLoadModule('/src/studio/scenarios/Primitive.tsx')

  function render(assign, options = {}) {
    const block = { id: 'cart', type: 'set', metadata: JSON.stringify({ assign, ...options }) }
    const props = {
      block,
      blocks: [block],
      options: new Map(),
      userId: 'u',
      serviceId: 's',
      workflowId: 'w',
    }
    return renderToStaticMarkup(h(LocaleProvider, {}, h(Primitive, props)))
  }

  for (const locale of ['ru', 'en']) {
    const ru = locale === 'ru'
    Object.defineProperty(globalThis, 'localStorage', {
      value: { getItem: () => locale },
      configurable: true,
    })

    const simple = render([{ op: 'set', var: 'state.city', value: '"London"' }])
    assert.match(simple, /value="London"/)
    assert.match(simple, ru ? /Записать/ : />Set</)
    assert.doesNotMatch(
      simple,
      /Минимум|Minimum|Только если|Only if|Поле для поиска|Field to match|<textarea|aria-expanded="true"/,
    )

    const limits = render(
      [
        {
          op: 'decrement',
          var: 'dialog.balance',
          value: 5,
          min: 0,
          max: '100 + 20',
          when: 'dialog.balance >= 5',
        },
        { op: 'append', var: 'dialog.history', value: '"paid"', max_items: 12 },
      ],
      { expect: 'dialog.active == true' },
    )
    assert.match(limits, /value="0"/)
    assert.match(limits, /100 \+ 20/)
    assert.match(limits, /dialog\.balance &gt;= 5/)
    assert.match(limits, /dialog\.active == true/)
    assert.match(limits, /value="12"/)
    assert.match(limits, ru ? /из начала списка/ : /beginning of the list/)

    const target = 'dialog.cart'
    const zeroes = render([{ op: 'remove_where', var: target, match: 'it == 0' }])
    assert.match(zeroes, ru ? /Тип значения/ : /Value type/)
    assert.match(zeroes, /value="0"/)
    assert.doesNotMatch(zeroes, /it == 0|Условие отбора|Match condition|Заменить на|Replace with/)

    const replace = render([
      { op: 'update_where', var: target, match: 'it == "old"', update: '"new"' },
    ])
    assert.match(replace, /value="old"/)
    assert.match(replace, /value="new"/)
    assert.match(replace, ru ? /Заменить на/ : /Replace with/)
    assert.doesNotMatch(replace, /<textarea|Условие отбора|Match condition/)

    const complex = render([{ op: 'remove_where', var: target, match: 'it > 1 && it < 10' }])
    assert.match(complex, /it &gt; 1 &amp;&amp; it &lt; 10/)
    assert.match(complex, ru ? /Условие отбора/ : /Match condition/)

    const remove = render([{ op: 'remove_where', var: target, match: 'it.qty == 0' }])
    assert.match(remove, /it\.qty == 0/)
    assert.doesNotMatch(
      remove,
      /Новое значение элемента|New item value|Поле для поиска|Field to match/,
    )

    const update = render([
      {
        op: 'update_where',
        var: target,
        match: 'it.qty == 1',
        update: '{"sku": it.sku, "qty": it.qty + value}',
        value: 9,
      },
    ])
    assert.match(update, /it\.qty == 1/)
    assert.match(update, /it\.qty \+ value/)
    assert.match(update, /value="9"/)

    const upsert = render([
      {
        op: 'upsert_by',
        var: target,
        key: 'sku',
        value: 'state.product',
        update: '{"sku": it.sku, "qty": it.qty + value.qty}',
      },
    ])
    assert.match(upsert, /value="sku"/)
    assert.match(upsert, /state\.product/)
    assert.match(upsert, /it\.qty \+ value\.qty/)
    assert.doesNotMatch(upsert, /Какие элементы изменить|Which items to update/)
  }
})
